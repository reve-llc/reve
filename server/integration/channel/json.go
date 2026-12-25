package channel

import (
	"bytes"
	"encoding/json"
	"io"
)

func singleJSON(data []byte, target any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
