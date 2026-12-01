package gmclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"

	"messages-native/internal/domain"
)

// gaiaStage names the step of Google-account pairing an error came from.
type gaiaStage string

const (
	stageConfig gaiaStage = "config"
	stageStart  gaiaStage = "start"
	stageFinish gaiaStage = "finish"
)

// requestErrorUnauthenticated is Google's error type for refused credentials
// (the spike saw type 16 with HTTP 401 for bad cookies).
const requestErrorUnauthenticated = 16

// pairingCodePatterns pull libgm's numeric codes and enum names out of the
// errors it formats with fmt (pair_google.go). Only these go to the log; the
// error text itself never does (R-LG-2).
var pairingCodePatterns = []*regexp.Regexp{
	regexp.MustCompile(`unknown error pairing: (\d+/[A-Z0-9_]+)`),
	regexp.MustCompile(`\(code: (\d+/\d+)\)`),
	regexp.MustCompile(`unsupported (?:key derivation|verification code) version (\d+)`),
}

// mapGaiaError turns a libgm pairing error into the port error of
// docs/architecture.md §14.2 (table). codes holds libgm's numeric pairing
// codes, for a class-only log line, or "".
func mapGaiaError(stage gaiaStage, err error) (mapped error, codes string) {
	codes = pairingCodes(err)
	switch {
	case errors.Is(err, context.Canceled):
		return err, codes
	case errors.Is(err, libgm.ErrNoCookies):
		return fmt.Errorf("%w: no cookies", domain.ErrInvalidArgument), codes
	case errors.Is(err, libgm.ErrNoDevicesFound), errors.Is(err, libgm.ErrPhoneNotFound):
		return domain.ErrNoPhoneOnAccount, codes
	case errors.Is(err, libgm.ErrPairingInitTimeout):
		return domain.ErrPhoneUnreachable, codes
	case errors.Is(err, libgm.ErrIncorrectEmoji):
		return domain.ErrWrongEmoji, codes
	case errors.Is(err, libgm.ErrPairingCancelled):
		return domain.ErrPairingCancelled, codes
	case errors.Is(err, libgm.ErrPairingTimeout):
		return domain.ErrPairingTimeout, codes
	case stage == stageFinish && errors.Is(err, context.DeadlineExceeded):
		return domain.ErrPairingTimeout, codes
	case errors.Is(err, errBlockedHost):
		return fmt.Errorf("%w (blocked host)", domain.ErrProtocol), codes
	case cookiesRefused(err):
		return domain.ErrCookiesRejected, codes
	case isNetworkError(err):
		return wrapErr(err), codes // the network, not the cookies: retryable
	case stage == stageConfig:
		return domain.ErrCookiesRejected, codes // Google would not hand out the config
	default:
		return fmt.Errorf("%w (gaia pairing %s)", domain.ErrProtocol, stage), codes
	}
}

// cookiesRefused: Google rejected the account credentials.
func cookiesRefused(err error) bool {
	if errors.Is(err, events.ErrCallerNoPermission) {
		return true
	}
	var requestErr events.RequestError
	if errors.As(err, &requestErr) {
		if requestErr.Data != nil && requestErr.Data.GetType() == requestErrorUnauthenticated {
			return true
		}
		if requestErr.HTTP != nil && unauthorizedStatus(requestErr.HTTP.Resp) {
			return true
		}
	}
	var httpErr events.HTTPError
	return errors.As(err, &httpErr) && unauthorizedStatus(httpErr.Resp)
}

func unauthorizedStatus(resp *http.Response) bool {
	return resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden)
}

func pairingCodes(err error) string {
	text := err.Error() // matched only, never logged
	for _, pattern := range pairingCodePatterns {
		if m := pattern.FindStringSubmatch(text); m != nil {
			return m[1]
		}
	}
	return ""
}
