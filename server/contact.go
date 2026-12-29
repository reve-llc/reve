package main

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const officeEmail = "admin@reve-tropical.com"

type contactInquiry struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Message string `json:"message"`
}

func (a *app) contact(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		writeJSON(w, http.StatusOK, map[string]bool{"enabled": a.sendContact != nil})
		return
	}
	var in contactInquiry
	if !readJSON(w, r, &in) {
		return
	}
	in.Name, in.Email, in.Message = strings.TrimSpace(in.Name), strings.TrimSpace(in.Email), strings.TrimSpace(in.Message)
	address, err := mail.ParseAddress(in.Email)
	if err != nil || !validEmail(in.Email) || address.Address != in.Email ||
		in.Name == "" || strings.ContainsAny(in.Name, "\r\n") || utf8.RuneCountInString(in.Name) > 100 ||
		in.Message == "" || utf8.RuneCountInString(in.Message) > 2000 {
		writeError(w, http.StatusBadRequest, "Check your name, email address and message.")
		return
	}
	if a.sendContact == nil {
		writeError(w, http.StatusServiceUnavailable, "Email the office directly.")
		return
	}
	if !a.allowAuthAttempts(w, r, authBudget{"contact", 20, time.Minute},
		authBudget{"contact:" + hex.EncodeToString(tokenHash(strings.ToLower(in.Email))), 3, 10 * time.Minute}) {
		return
	}
	if err := a.sendContact(r, in); err != nil {
		writeError(w, http.StatusBadGateway, "We couldn’t confirm delivery.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Only the office receives inquiries. Visitor content stays in the plain text body
// apart from the validated reply address. Do not log messages or SMTP responses.
func (in contactInquiry) emailBody() string {
	body := "From " + in.Name + " <" + in.Email + ">\r\n\r\n" + in.Message
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	var out strings.Builder
	fmt.Fprintf(&out, "From: %s\r\nTo: %s\r\nReply-To: %s\r\nDate: %s\r\n", officeEmail, officeEmail, in.Email, time.Now().Format(time.RFC1123Z))
	out.WriteString("Subject: Website inquiry\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	for len(encoded) > 76 {
		out.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	return out.String() + encoded + "\r\n"
}

func configuredContactMail() func(*http.Request, contactInquiry) error {
	host, user, pass := os.Getenv("REVE_CONTACT_SMTP_HOST"), os.Getenv("REVE_CONTACT_SMTP_USER"), os.Getenv("REVE_CONTACT_SMTP_PASSWORD")
	if host == "" || user == "" || pass == "" {
		return nil
	}
	return func(r *http.Request, in contactInquiry) error {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		dialer := tls.Dialer{Config: &tls.Config{ServerName: host}}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, "465"))
		if err != nil {
			return err
		}
		defer conn.Close()
		deadline, _ := ctx.Deadline()
		if err := conn.SetDeadline(deadline); err != nil {
			return err
		}
		client, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		if err := client.Auth(smtp.PlainAuth("", user, pass, host)); err != nil {
			return err
		}
		if err := client.Mail(officeEmail); err != nil {
			return err
		}
		if err := client.Rcpt(officeEmail); err != nil {
			return err
		}
		data, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := data.Write([]byte(in.emailBody())); err != nil {
			return err
		}
		return data.Close()
	}
}
