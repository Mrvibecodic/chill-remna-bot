package web

import (
	"bytes"
	"encoding/json"
	"io"
)

// decodeAdminJSON accepts one JSON value with no unknown object fields.
func decodeAdminJSON(body []byte, dst any) error {
	if body = bytes.TrimSpace(body); len(body) == 0 || body[0] != '{' {
		return io.ErrUnexpectedEOF
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return io.ErrUnexpectedEOF
	}
	return nil
}
