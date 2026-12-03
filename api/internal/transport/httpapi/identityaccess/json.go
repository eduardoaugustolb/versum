package identityaccess

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

const maxAuthJSONBodyBytes = 16 << 10 // 16 KiB

var (
	errInvalidContentType = errors.New("invalid content type")
	errBodyTooLarge       = errors.New("request body too large")
	errInvalidJSONBody    = errors.New("invalid json body")
)

func decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	ct := r.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		return errInvalidContentType
	}
	if charset, ok := params["charset"]; ok && !strings.EqualFold(charset, "utf-8") {
		return errInvalidContentType
	}
	if r.Body == nil {
		return errInvalidJSONBody
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAuthJSONBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errBodyTooLarge
		}
		return errInvalidJSONBody
	}
	// Reject trailing tokens or concatenated JSON documents.
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errBodyTooLarge
		}
		return errInvalidJSONBody
	}
	return nil
}

func writeDecodeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBodyTooLarge):
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
	case errors.Is(err, errInvalidContentType):
		http.Error(w, "invalid content type", http.StatusBadRequest)
	default:
		http.Error(w, "invalid body", http.StatusBadRequest)
	}
}
