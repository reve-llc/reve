package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const bedsBase = "https://api.beds24.com/v2"

var errBedsRetry = errors.New("Beds24 request deferred")
var errBedsQuota = errors.New("Beds24 quota unavailable")
var errBedsDenied = errors.New("Beds24 access withdrawn")

// Callers hold the connection and consent row during each bounded exchange.
// The quota lock serializes all connections sharing a Beds24 account.
type bedsClient struct {
	bedsBinding
	tx     pgx.Tx
	now    time.Time
	access string
}

func bedsNumber(n int64) string { return strconv.FormatInt(n, 10) }

// Use the same account-before-unit lock order during imports and closures.
func (c *bedsClient) lockQuota(ctx context.Context) error {
	if _, err := c.tx.Exec(ctx, `INSERT INTO beds_quota(account) VALUES($1) ON CONFLICT DO NOTHING`, c.BedsAccount); err != nil {
		return err
	}
	var delayed bool
	if err := c.tx.QueryRow(ctx, `SELECT coalesce(retry_at>$2,false) FROM beds_quota WHERE account=$1 FOR UPDATE`, c.BedsAccount, c.now).Scan(&delayed); err != nil {
		return err
	}
	if delayed {
		return errBedsQuota
	}
	return nil
}

func (c *bedsClient) reserve(ctx context.Context, operation string) error {
	if err := c.lockQuota(ctx); err != nil {
		return err
	}
	tag, err := c.tx.Exec(ctx, `INSERT INTO beds_requests(account,requested_at,mapping_id,version,operation)
  SELECT $1,$2,$3,$4,$5 WHERE (SELECT count(*) FROM beds_requests WHERE account=$1 AND requested_at>$2::timestamptz-interval '1 hour')<$6`,
		c.BedsAccount, c.now, c.Mapping, c.Version, operation, c.HourlyLimit)
	if err == nil && tag.RowsAffected() != 1 {
		return errBedsQuota
	}
	return err
}

func bedsDelay(h http.Header, now time.Time) time.Time {
	remaining := h.Get("X-FiveMinCreditLimit-Remaining")
	if remaining == "" {
		remaining = h.Get("X-Five-Min-Limit-Remaining")
	}
	var until time.Time
	if credits, err := strconv.ParseFloat(remaining, 64); err == nil && credits < 1 {
		reset := h.Get("X-FiveMinCreditLimit-ResetsIn")
		if reset == "" {
			reset = h.Get("X-Five-Min-Limit-Resets-In")
		}
		seconds, err := strconv.ParseUint(reset, 10, 32)
		if err != nil || seconds == 0 {
			seconds = 300
		}
		until = now.Add(time.Duration(seconds) * time.Second)
	}
	retry := h.Get("Retry-After")
	at, err := http.ParseTime(retry)
	if seconds, e := strconv.ParseUint(retry, 10, 32); e == nil {
		at = now.Add(time.Duration(seconds) * time.Second)
	} else if err != nil {
		return until
	}
	if at.After(until) {
		return at
	}
	return until
}

func (c *bedsClient) call(ctx context.Context, path string, q url.Values, body []byte, out any) error {
	method := http.MethodGet
	if len(body) > 0 {
		method = http.MethodPost
	}
	// HTTP must time out before the scheduler transaction, so a slow
	// provider still consumes quota and commits the shared backoff.
	deadline := time.Now().Add(4 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Add(-time.Second).Before(deadline) {
		deadline = end.Add(-time.Second)
	}
	if !deadline.After(time.Now()) {
		return errBedsQuota
	}
	if err := c.reserve(ctx, method+" "+path); err != nil {
		return err
	}
	callCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	req, err := http.NewRequestWithContext(callCtx, method, bedsBase+path, bytes.NewReader(body))
	if err != nil {
		return errBedsRetry
	}
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if path == "/authentication/token" {
		req.Header.Set("refreshToken", c.RefreshToken)
	} else {
		req.Header.Set("token", c.access)
	}
	// No redirect, pagination link or webhook can change the destination.
	res, err := calendarClient.Do(req)
	var until time.Time
	ok := false
	if err == nil {
		defer res.Body.Close()
		until = bedsDelay(res.Header, c.now)
		if res.StatusCode == 401 || res.StatusCode == 403 || strings.HasPrefix(path, "/authentication/") && res.StatusCode == 400 {
			return errBedsDenied
		}
		if res.StatusCode == 429 && !until.After(c.now) {
			until = c.now.Add(recoveryInterval)
		}
		const limit = 4 << 20
		data, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
		ok = e == nil && len(data) <= limit && res.StatusCode == 200 && json.Unmarshal(data, out) == nil
	}
	_, err = c.tx.Exec(ctx, `UPDATE beds_quota SET failures=CASE WHEN $2 THEN 0 ELSE least(6,failures+1) END,
  retry_at=greatest($3::timestamptz,CASE WHEN NOT $2 THEN $4::timestamptz+interval '1 minute'*(1<<failures) END)
  WHERE account=$1`, c.BedsAccount, ok, until, c.now)
	if err != nil {
		return err
	}
	if !ok {
		return errBedsRetry
	}
	return nil
}

type bedsToken struct {
	token   string
	expires time.Time
	checked time.Time
	scopes  []string
}

// Rotating a credential or changing the bound property invalidates this
// process-local cache. Tokens are never persisted or included in errors.
var bedsTokens sync.Map

func (c *bedsClient) authenticate(ctx context.Context, required ...string) error {
	key := sha256.Sum256([]byte(bedsNumber(c.BedsAccount) + "/" + bedsNumber(c.BedsProperty) + "/" + c.Token + "\x00" + c.RefreshToken))
	item, _ := bedsTokens.Load(key)
	auth, _ := item.(bedsToken)
	if !auth.expires.After(c.now.Add(time.Minute)) {
		auth = bedsToken{token: c.Token, expires: c.now.Add(24 * time.Hour)}
		if c.RefreshToken != "" {
			var v struct {
				Token     string
				ExpiresIn int
			}
			if err := c.call(ctx, "/authentication/token", nil, nil, &v); err != nil {
				return err
			}
			if v.Token == "" || v.ExpiresIn <= 60 || v.ExpiresIn > 86400 {
				return errBedsDenied
			}
			auth.token = v.Token
			auth.expires = c.now.Add(time.Duration(v.ExpiresIn) * time.Second)
			bedsTokens.Store(key, auth)
		}
	}
	c.access = auth.token
	if !auth.checked.After(c.now.Add(-recoveryInterval)) {
		var v struct {
			ValidToken bool
			Token      struct {
				OwnerID        int64
				OnlyPropertyID *int64
				Scopes         []string
			}
		}
		if err := c.call(ctx, "/authentication/details", nil, nil, &v); err != nil {
			return err
		}
		if !v.ValidToken || v.Token.OwnerID != c.BedsAccount || v.Token.OnlyPropertyID != nil && *v.Token.OnlyPropertyID != c.BedsProperty {
			return errBedsDenied
		}
		auth.scopes, auth.checked = v.Token.Scopes, c.now
		bedsTokens.Store(key, auth)
	}
	for _, scope := range required {
		_, group, _ := strings.Cut(scope, ":")
		if !slices.Contains(auth.scopes, scope) && !slices.Contains(auth.scopes, "all:"+group) {
			return errBedsDenied
		}
	}
	return nil
}
