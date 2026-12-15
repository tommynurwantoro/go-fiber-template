---
name: adding-api-resource
description: Use when adding a new entity, CRUD resource, REST endpoint, domain error, permission, or database table to this Go Fiber template, or when a new endpoint returns 500 instead of the expected 4xx, the app panics at startup with a gontainer inject error, or tests fail with "package .../mocks is not in std".
---

# Adding an API Resource

## Overview

A resource in this template touches about 12 places across 4 layers. Most omissions still compile and only fail at runtime: a missing DI registration panics on `appContainer.Ready()`, an unmapped domain error becomes a 500, an unknown validator tag panics inside the request. Work through the checklist in order; each row names a reference file to copy from.

Request flow: `router` -> `JWTAuth` middleware -> `handler` (HTTP only) -> `service` (business rules, `context.Context`, no Fiber) -> `domain/repository` interface (port) -> `adapter/database/repository` impl (GORM) -> Postgres.

## Checklist

| # | File (create or edit) | What | Copy from |
|---|---|---|---|
| 1 | `internal/adapter/database/migrations/` | `make migration-<plural>` creates `<ts>_create-table-<plural>.{up,down}.sql`. Write real SQL. Schema lives here, never in `AutoMigrate`. | `..._create-table-tokens.up.sql` |
| 2 | `internal/domain/<entity>.go` | GORM entity, `uuid.UUID` ID, `json:"-"` on secrets. GORM tags must mirror the SQL constraints (unique, composite unique via a shared `uniqueIndex:<name>`), because repository tests build tables with `AutoMigrate` on SQLite, not from the migrations. | `domain/user.go` |
| 3 | `internal/domain/myerrors/<entity>.go` | Sentinel errors: `ErrXNotFound`, `ErrXAlreadyExists`, `ErrXFailed`. | `myerrors/user.go` |
| 4 | `internal/adapter/rest/error_mapper.go` | Add EVERY new error to BOTH `CodeMap` (app code) and `StatusMap` (HTTP status). Unmapped = 500 `APP05`. | existing entries |
| 5 | `internal/domain/repository/<entity>_repository.go` | Port interface + `//go:generate` line (destination below). | `repository/token_repository.go` |
| 6 | `internal/adapter/database/repository/<entity>_repository.go` | GORM impl, `DB database.DatabaseAdapter \`inject:"database"\``. `Create` must set `x.ID = uuid.Must(uuid.NewV7())`; neither the DB nor a hook generates IDs. | `user_repository.go` (see Traps) |
| 7 | `internal/application/model/<entity>.go` | Request DTOs with `validate` tags, response DTOs. Never return domain entities from handlers. | `model/user.go` |
| 8 | `internal/application/service/<entity>_service.go` | Interface + `//go:generate` + `Impl` with `inject` tags. | `user_service.go` |
| 9 | `internal/application/handler/<entity>_handler.go` | Interface + `Impl`, swagger annotations. | `user_handler.go` |
| 10 | `internal/bootstrap/adapter.go`, `application.go` | Register repo in `RegisterRepositories`, service in `RegisterServices`, handler in `RegisterHandlers` BEFORE the `"router"` line. Name string must equal the `inject:"..."` tag exactly. `Startup()` runs in registration order, so the router stays last. | existing lines |
| 11 | `internal/application/router/router.go` | Add handler field with `inject` tag, mount under `v1` group, protect with `JWTAuth(rights...)`. | users block |
| 12 | `config/roles.go` | New rights (e.g. `"getProducts"`, `"manageProducts"`) added to the roles that hold them. | `allRoles` |
| 13 | tests | Service test with mocks, repository test with SQLite. Add every new request DTO to `model_test.go`, which runs the real validator over each one and fails on an unknown tag. | `user_service_test.go`, `user_repository_test.go`, `model/model_test.go` |

## Core Patterns

**go:generate destinations** (mocks are gitignored; tests do not compile until generated):
```go
// in internal/domain/repository/product_repository.go
//go:generate mockgen -source=product_repository.go -destination=../../adapter/database/repository/mocks/product_repository.go -package=mocks
// in internal/application/service/product_service.go
//go:generate mockgen -source=product_service.go -destination=mocks/product_service.go -package=mocks
```

**Repository: check `Error` before `RowsAffected`, translate GORM errors to domain errors:**
```go
func (r *ProductRepositoryImpl) Update(ctx context.Context, p *domain.Product) error {
	res := r.DB.GetDB().WithContext(ctx).Where("id = ? AND owner_id = ?", p.ID, p.OwnerID).Updates(p)
	if res.Error != nil {
		if errors.Is(res.Error, gorm.ErrDuplicatedKey) { // works because gorm.Config.TranslateError = true
			return myerrors.ErrProductAlreadyExists
		}
		golog.Error("update product", res.Error)
		return myerrors.ErrUpdateProductFailed
	}
	if res.RowsAffected == 0 {
		return myerrors.ErrProductNotFound
	}
	return nil
}
```
Use a fresh chain for count and page queries (`base := db.Model(&domain.Product{}).Where(...)`, then `base.Session(&gorm.Session{}).Count(&n)` and `base.Session(&gorm.Session{}).Limit(l).Offset(o).Find(&out)`). Never `Find` everything to count it.

**Service: framework-free, validates, enforces ownership:**
```go
func (s *ProductServiceImpl) Create(ctx context.Context, ownerID uuid.UUID, req *model.CreateProductRequest) (*domain.Product, error) {
	if err := s.Validator.Validate(ctx, req); err != nil {
		return nil, err // MapValidationError -> 400 APP03 with per-field error_list
	}
	return s.ProductRepository.Create(ctx, &domain.Product{Name: req.Name, PriceCents: req.PriceCents, OwnerID: ownerID})
}
```
Return the validation error as-is. Wrapping it into `myerrors.ErrInvalidRequest` drops the field-level messages.

**Handler: HTTP only.**
```go
func (h *ProductHandlerImpl) Create(c *fiber.Ctx) error {
	user, ok := c.Locals("user").(*domain.User)
	if !ok || user == nil {
		return myerrors.ErrInvalidToken
	}
	req := new(model.CreateProductRequest)
	if err := c.BodyParser(req); err != nil { // req, not &req
		return myerrors.ErrInvalidRequest // 400 + APP03
	}
	p, err := h.ProductService.Create(c.UserContext(), user.ID, req)
	if err != nil {
		return err // central ErrorHandler maps it
	}
	return c.Status(fiber.StatusCreated).JSON(formatter.NewSuccessResponse(formatter.Success, "Create product successfully", toProductResponse(p)))
}
```
- Path IDs: `uuid.Parse(c.Params("productId"))`, return `myerrors.ErrInvalidRequest` on failure. Never name a path param `:userId` unless it really is the caller's user ID (see Authorization).
- Set path-derived fields AFTER `BodyParser`, or the body can overwrite them.
- Pagination: clamp `page >= 1`, `1 <= limit <= 100` before calling the service.

**Validation tags:** built-in go-playground tags plus the custom `strong-password` and `bcrypt-max` only. Any password that gets hashed needs `bcrypt-max` (72 bytes): `max` counts characters, so a non-ASCII password can pass `max=72` and then fail bcrypt with a 500. `required` on a number rejects `0`; for fields where 0 is valid use `gte=0` (or a pointer with `required`). Any other unknown tag (for example `password`) panics at validation time. New custom tags go in `internal/pkg/validator/custom_validator.go` with a translation.

**Authorization:** `JWTAuth("right")` checks role rights. Its self-access bypass only compares against a `:userId` path param, so it does nothing for other resources. Ownership ("users see only their own") belongs in the service: pass `user.ID` down and filter by `owner_id` in the repository.

One route with role-dependent scope (admins see all, users see their own): protect it with `JWTAuth()` (no rights), pass the caller to the service, and decide there:
```go
seeAll := slices.Contains(config.RoleRights[caller.Role], "getProducts")
```
Insufficient rights in `JWTAuth` return HTTP 403 with app code `APP07`.

**Errors:** return a mapped `myerrors.Err...` sentinel. A bare `fiber.NewError(status, msg)` also works (the app code is derived from the HTTP status) but bypasses the error maps, so prefer sentinels. Any unmapped error is a 500 whose message is replaced by `Internal server error`; the real text only goes to the log.

**Single-use tokens:** if the feature issues a one-time token (invite, magic link), store `crypto.HashToken(raw)`, never the raw JWT, and redeem it with an atomic delete like `TokenRepository.DeleteByTokenAndUserID`. See `TokenService.ConsumeToken`.

**Signing a user out:** access and refresh tokens both carry `users.token_version`, and `JWTAuth` / `RefreshAuth` reject a token whose version is older. Anything that must end every session (password change, account recovery) bumps `token_version` in the same UPDATE that makes the change, as `UserRepository.Update` and `UpdatePassOrVerify` do for passwords. Deleting stored tokens afterwards is cleanup, not the revocation.

**Account-changing endpoints:** a user changing their own email or password must give `current_password` (`UserService.UpdateUser` checks it unless `ActorID` is set and is someone else; handlers set `ActorID` from `c.Locals("user")`, never from the body). Links mailed to a user (verify, reset) carry the address they were sent to and only work while the account still has it. Put `middleware.LimiterConfig` + `middleware.ResolveErrors` in front of any route outside `/auth` that checks a password. Public endpoints that take an email (register, forgot-password) answer the same whether or not the account exists and send their email after the response (`runInBackground`); keep new ones that way, and give any endpoint that sends email an `EmailLimiterConfig`. Use `runInBackground`, never a bare `go`: shutdown waits for it before closing the database. Pass the task plain values, never the `*fiber.Ctx`. If a token's email fails to send, revoke the token so its cooldown doesn't block the retry.

## Verify

Run all of these; every one must pass before reporting done:
```bash
[ -f .env ] || cp .env.example .env
go install go.uber.org/mock/mockgen@v0.6.0   # match go.mod, not @latest
go generate ./...                 # regenerates mocks (gitignored); `make tests` also does this
go build ./...
go test ./... -count=1
golangci-lint run --tests=false  # what CI runs; `make lint` also lints tests
make swagger                      # after changing handler annotations
make migrate-up
migrate -database "postgres://$DATABASE_USER:$DATABASE_PASSWORD@$DATABASE_HOST:${DATABASE_PORT:-5432}/$DATABASE_NAME?sslmode=disable" \
  -path internal/adapter/database/migrations down 1 && make migrate-up   # proves the down file works
make start                        # boots: catches DI name mismatches that only fail in appContainer.Ready()
```
Do not use `make migrate-down` here: it rolls back every migration and waits on a y/N prompt.

Then hit the new endpoints with curl: happy path, 404 `APP04`, 409 `APP06`, 400 `APP03` for a malformed ID, 401 without a token, 403 with a non-privileged token. There is no API to create the first admin (`POST /v1/users` needs admin): register a user, then `UPDATE users SET role='admin' WHERE email='...'` with psql, then log in again.

## Conventions That Look Like Mistakes

| Existing code | Why, and what to do |
|---|---|
| Auth routes at `/auth/*`, not under `/v1` | historical; the rate limiter is bound to `rest.AuthRoutePrefix`. Mount new routes under `v1`. |
| `JWTAuth` self-access bypass compares the caller's ID with `:userId` | only meaningful on `/v1/users/:userId`; do not name other path params `:userId` |
| `middleware.ResolveErrors` right after the `/auth` limiter | the limiter reads the status right after `c.Next()`; without the shim returned errors look like 200s and are never counted. Keep the pair together for any new rate-limited group. |

## Common Mistakes

| Symptom | Cause |
|---|---|
| Startup panic `failed to populate graph: ...` | name in `RegisterService("x", ...)` differs from an `inject:"x"` tag, or the service was never registered |
| New error returns 500 `APP05` | error missing from `CodeMap` or `StatusMap` |
| `package app/.../mocks is not in std` | `go generate ./...` not run |
| `Undefined validation function '<tag>'` panic | unknown `validate` tag |
| Swagger page missing the endpoint | `make swagger` not run, or `@Router` path lacks `/v1` |
| 500 `Internal server error` with no detail | unmapped error; the real message is in the app log under the request's `trace_id` |
| Table missing at runtime | migration not applied; app does not AutoMigrate |
