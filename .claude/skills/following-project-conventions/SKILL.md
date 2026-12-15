---
name: following-project-conventions
description: Use when writing, changing, reviewing or testing any Go code in this go-fiber-template repo (handler, service, repository, DTO, domain error, migration, middleware, test), before reporting such work as done or committing it, or when gofmt, goimports or golangci-lint report issues, CI lint fails, or git shows files as modified that were never edited.
---

# Following Project Conventions

## Overview

New code should read as if the same person wrote the whole repo: find the closest existing example in the same layer, copy its shape, change only what the task needs. This skill gives the shape of each layer, where tests go, and the checks that must pass before work counts as done. Adding a whole resource (table, entity, CRUD endpoints, DI wiring)? Use the `adding-api-resource` skill for that checklist; this one covers style and verification for any change.

## Where Code Goes

Request flow: `router` -> middleware (`JWTAuth`) -> `handler` -> `service` -> `domain/repository` (interface) -> `adapter/database/repository` (GORM) -> Postgres.

| Change | Code | Tests | Copy from |
|---|---|---|---|
| HTTP parsing, path params, status codes, swagger | `internal/application/handler/<x>_handler.go` | `handler/*_test.go`, package `handler`, using the shared helpers in `auth_handler_test.go` | `user_handler.go` |
| Business rule, validation, orchestration | `internal/application/service/<x>_service.go` | `<x>_service_test.go`, testify suite with gomock repos | `user_service.go` |
| SQL / GORM | `internal/adapter/database/repository/<x>_repository.go` + interface in `internal/domain/repository/` | `<x>_repository_test.go`, suite on in-memory SQLite | `user_repository.go` |
| Schema | `internal/adapter/database/migrations/<ts>_<verb>-<what>.{up,down}.sql` + matching gorm tag on the domain field | repository test (SQLite builds tables from gorm tags) | `20261215000000_add-token-version-to-users.*` |
| Request / response shape | `internal/application/model/<x>.go` | add request DTOs to `model/model_test.go` | `model/user.go` |
| New failure case | `internal/domain/myerrors/<x>.go` + BOTH maps in `internal/adapter/rest/error_mapper.go` | assert status in a handler test | `myerrors/user.go` |
| Cross-cutting HTTP behaviour | `internal/pkg/middleware/` | `middleware/*_test.go` | `limiter.go` |

## How the Code Is Written

**Every method:**
- Receiver name: the one already used in that file (`u *UserServiceImpl`, `s *AuthServiceImpl`, `a *AuthHandlerImpl`, `r *UserRepositoryImpl`).
- Blank lines: one after every `if ... { ... }` block that is followed by more statements, and one before the final `return`:
  ```go
  if err := u.UserRepository.UpdateLastLogin(ctx, id, now); err != nil {
  	golog.Error("Error recording last login", err)
  	return
  }

  user.LastLoginAt = &now
  ```
- `govet shadow` is strict: a second error in the same scope gets its own name (`errCreate`, `errRevoke`, `sendErr`), never a second `err :=`.
- `errors.Is` for comparisons. Lines up to 120 chars; functions under 100 lines / 50 statements.
- Time is `time.Now().UTC()`.

**Handler** (HTTP only): parse with `c.BodyParser(req)` / `c.Params`, take the caller from `c.Locals("user").(*domain.User)`, call the service with `c.UserContext()`, `return err` unchanged (the central ErrorHandler maps it), answer with `c.Status(...).JSON(formatter.NewSuccessResponse(formatter.Success, "<Verb> <thing> successfully", data))`. Map domain entities to response DTOs; never return a domain struct. Swagger block in the same column layout as its neighbours.

**Service** (no Fiber import): signature `(ctx context.Context, req *model.XRequest) (*domain.X, error)`, IDs as `string`. First line validates: `if err := u.Validator.Validate(ctx, req); err != nil { return nil, err }` (return the validation error as-is). Best-effort cleanup after the real change succeeded: log and continue, do not fail the request.

**Repository**: `r.DB.GetDB().WithContext(ctx)`. Check `result.Error` first: log with `golog.Error("Error <doing x>", err)` and return a `myerrors` sentinel. Then `RowsAffected == 0` -> `ErrXNotFound`. Callers never see GORM errors.

**Errors**: `ErrXxx = errors.New("lowercase message")` in `myerrors`, grouped by entity. A client-facing error goes in BOTH `CodeMap` and `StatusMap`; a `*Failed` error stays unmapped on purpose (500, message hidden).

**DTOs**: `XRequest` / `XResponse`, snake_case `json` tags, an `example` tag on every field, `validate` tags on requests. Nullable values are pointers.

**Domain entities**: every field has the `gorm` tag that mirrors its SQL column (`gorm:"default:...;not null"`, `uniqueIndex`), and `json:"-"` on anything internal.

**Comments** say why, not what: a non-obvious contract on an interface method, a trap a reader would fall into, why a value or order matters. A field's meaning is documented once, on the domain entity field; the DTO fields that copy it (`GetUserResponse`, `UpdateUserResponse`, ...) carry no comment.

**Logging**: `golog.Error("Error <doing x>", err)` / `golog.Info(...)`. No `fmt.Print*`, no `log.*`.

**Imports**: one block of `app/...` and standard library (goimports treats the module name `app` as standard library), a blank line, then third party. Running goimports produces this.

## How Tests Are Written

- Names: `TestThing_Behaviour` (functions) or `(s *xTestSuite) TestMethod_Case()` (suites). Group suite tests under `// ==================== Method Tests ====================`.
- A test that pins a fixed bug starts with `// Regression: <what used to go wrong>.`
- Several inputs, one behaviour: table-driven with `map[string]struct{...}` and `t.Run(name, ...)`.
- Handler tests: `d := newDeps(t)`, set `d.<mock>.EXPECT()`, `resp, body := do(t, newApp(d, user), jsonReq(method, path, json))`. `do` already decodes the envelope into `body`; add a route to `newApp` if the handler is not registered there. Do not write a second request or decode helper.
- Background work (emails): `d.pending` holds scheduled tasks, `d.flush()` runs them; set expectations for background calls before `flush`.
- Service tests: add methods to the existing suite (`s.mockUserRepo`, `s.mockTokenRepo`, `s.ctx`, `s.testUUID`); use `gomock.InOrder` when order matters.

## Done Means All of These Pass

Run each, in this order, and read every line of output:

```bash
gofmt -l $(git diff --name-only --diff-filter=AM -- '*.go'; git ls-files -o --exclude-standard -- '*.go')   # must print nothing
go generate ./... && go build ./... && go vet ./...
go test ./... -count=1
golangci-lint run --tests=false    # exactly what CI runs: must say "0 issues."
make swagger                       # when a handler's swagger comments changed; commit docs/
```

Every issue reported in a file you created or edited is yours to fix, including goimports alignment. "Pre-existing" applies only to a file you did not touch, and only after you have checked that file is unchanged in `git diff`. `golangci-lint run` without `--tests=false` also reports 4 known `revive` issues in `internal/pkg/middleware/helper_test.go`; those are the only expected ones.

**If `git status` lists files you never edited, or gofmt/goimports flag nearly every file:** the checkout has CRLF line endings (`core.autocrlf=true`) while git stores LF. That noise hides real findings. Look at your real diff with `git diff --ignore-cr-at-eol --stat`, and run gofmt and the linter on an LF copy of the tree:

```bash
rm -rf /tmp/lf && mkdir /tmp/lf && { git ls-files; git ls-files -o --exclude-standard; } | tar -cf - -T - | tar -xf - -C /tmp/lf
find /tmp/lf -name '*.go' -exec sed -i 's/\r$//' {} + && (cd /tmp/lf && go generate ./... && gofmt -l ./internal ./config ./cmd && golangci-lint run --tests=false)
```

In such a checkout, fix what the LF copy reports by editing the reported lines in your own files. `gofmt -w` or `goimports -w` on the real tree rewrites the line endings of every file it touches. Give new files the same line endings as the files next to them.

## Commits (only when asked)

Conventional commits: `fix:`, `feat:`, `docs:`, `ci:`, `build:`; `docs(skill):` for `.claude/skills` changes, committed separately from code. Subject in the imperative, under 72 chars. Body: one bullet per change saying what was wrong and why the change fixes it, wrapped at 72. Call out `BREAKING:` API changes.

## Common Mistakes

| Mistake | Consequence |
|---|---|
| Skipping gofmt / goimports on edited files | CI lint fails on alignment |
| Running `golangci-lint run ./...` and calling the findings "pre-existing" or "line endings" | real issues in your files ship |
| Second `err :=` in one scope | `govet shadow` fails CI |
| New request/decode helper in handler tests | duplicates `do` / `jsonReq` |
| Error added to `myerrors` but not to both maps | 500 `APP05` instead of the intended 4xx |
| Domain field without a `gorm` tag | SQLite test tables drift from the migration |
| `fmt.Println` / `log.Printf` | bypasses golog and the log redaction |
