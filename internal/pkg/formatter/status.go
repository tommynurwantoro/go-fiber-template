package formatter

type Status string

var (
	Success              Status = "success"
	CacheError           Status = "APP01"
	DatabaseError        Status = "APP02"
	InvalidRequest       Status = "APP03"
	DataNotFound         Status = "APP04"
	InternalServerError  Status = "APP05"
	DataConflict         Status = "APP06"
	Unauthorized         Status = "APP07"
	ExternalServiceError Status = "APP08"
	UnprocessableEntity  Status = "APP09"
	TooManyRequest       Status = "APP10"
)

func (s Status) String() string {
	return string(s)
}

// StatusFromHTTP picks the app status code for errors that only carry an HTTP
// status, such as *fiber.Error.
func StatusFromHTTP(httpStatus int) Status {
	switch httpStatus {
	case 400:
		return InvalidRequest
	case 401, 403:
		return Unauthorized
	case 404:
		return DataNotFound
	case 409:
		return DataConflict
	case 422:
		return UnprocessableEntity
	case 429:
		return TooManyRequest
	default:
		if httpStatus < 500 && httpStatus >= 400 {
			return InvalidRequest
		}
		return InternalServerError
	}
}
