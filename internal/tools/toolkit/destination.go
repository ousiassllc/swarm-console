package toolkit

import (
	"errors"

	"github.com/ousiassllc/swarm-console/internal/apperr"
	"github.com/ousiassllc/swarm-console/internal/destination"
)

// DestinationErr は通知先のマスターの失敗を API のエラーにする（notify_add・notify_list・notify_remove・notify_set_secret・dispatch_task の notify_id）。
// 名前・URL・secret・token の誤りと重複は invalid_args（details.field だけ。値は入れない）、無い ID は not_found。field は ID の誤りを指す引数名。
func DestinationErr(err error, field string) error {
	switch {
	case errors.Is(err, destination.ErrInvalidName):
		return InvalidArg("name")
	case errors.Is(err, destination.ErrInvalidURL):
		return InvalidArg("url")
	case errors.Is(err, destination.ErrInvalidSecret):
		return InvalidArg("secret")
	case errors.Is(err, destination.ErrInvalidToken):
		return InvalidArg("token")
	case errors.Is(err, destination.ErrDuplicateName):
		return apperr.New(apperr.InvalidArgs, "field", "name", "reason", "duplicate")
	case errors.Is(err, destination.ErrInvalidID):
		return InvalidArg(field)
	case errors.Is(err, destination.ErrNotFound):
		return apperr.New(apperr.NotFound, "field", field)
	}
	return apperr.Wrap(apperr.Internal, err)
}
