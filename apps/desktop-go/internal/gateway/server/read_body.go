package server

import (
	"bytes"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// BodyTooLargeError is BodyTooLargeError.
type BodyTooLargeError struct{ MaxBytes int }

func (e *BodyTooLargeError) Error() string {
	return "请求体超过上限（" + strconv.Itoa(e.MaxBytes) + " 字节）"
}

var errBadJSON = errors.New("bad json")

// readBody is readBody: Content-Length precheck, streaming cap, "" → {}.
func readBody(req *http.Request, maxBytes int) (any, error) {
	if cl, ok := u.NodeHeader(req.Header, "content-length"); ok {
		if n, ok := u.ToNumber(cl), true; ok && !math.IsInf(n, 0) && !math.IsNaN(n) && n > float64(maxBytes) {
			return nil, &BodyTooLargeError{maxBytes}
		}
	}
	var buf bytes.Buffer
	_, err := io.Copy(&buf, io.LimitReader(req.Body, int64(maxBytes)+1))
	if buf.Len() > maxBytes {
		return nil, &BodyTooLargeError{maxBytes}
	}
	if err != nil {
		return nil, err
	}
	var d u.TextDecoder
	raw := d.Decode(buf.Bytes()) + d.Flush()
	if raw == "" {
		return u.NewObj(), nil
	}
	v, err := u.ParseString(raw)
	if err != nil {
		return nil, errBadJSON
	}
	return v, nil
}
