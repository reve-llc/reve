package main

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"testing"
)

func TestContactValidation(t *testing.T) {
	call := workspaceTestRequester(t, (&app{}).handler())
	const path = "/api/v1/contact"
	if !strings.Contains(call("GET", path, nil, "", nil, 200).Body.String(), `"enabled":false`) {
		t.Fatal("mail enabled without configuration")
	}
	for _, bad := range []contactInquiry{
		{" ", "test@example.com", "Hello"},
		{"Test", "user@example.com\r\nBcc: other@example.com", "Hello"},
		{"Test", "test@example.com", " "},
		{"Test", "test@example.com", strings.Repeat("a", 2001)},
	} {
		call("POST", path, bad, "", nil, 400)
	}
	call("POST", path, contactInquiry{"Test", "test@example.com", "Hello"}, "", nil, 503)
}

func TestContactDelivery(t *testing.T) {
	db := workspaceTestDatabase(t)
	if err := migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var sent []contactInquiry
	a := &app{db: db, sendContact: func(_ *http.Request, in contactInquiry) error {
		sent = append(sent, in)
		if len(sent) == 2 {
			return errors.New("mail unavailable")
		}
		return nil
	}}
	call := workspaceTestRequester(t, a.handler())
	in := contactInquiry{" Ana ", "test@example.com", "¿Cuándo puedo visitar?\n#1009"}
	for _, code := range []int{204, 502, 204, 429} {
		call("POST", "/api/v1/contact", in, "", nil, code)
	}
	if len(sent) != 3 || sent[0].Name != "Ana" {
		t.Fatal("unexpected delivery attempts")
	}
	msg, err := mail.ReadMessage(strings.NewReader(sent[0].emailBody()))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, msg.Body))
	if err != nil || msg.Header.Get("To") != officeEmail || msg.Header.Get("Reply-To") != in.Email || !strings.Contains(string(body), in.Message) {
		t.Fatal("invalid inquiry email")
	}
}
