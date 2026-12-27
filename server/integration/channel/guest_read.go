package channel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	b "github.com/reve-llc/reve/server/integration"
)

// GuestRead is scoped to a previously identified conversation. No account
// directory, reservation search or outbound operation is needed.
type GuestRead struct {
	Channel b.Channel `json:"channel"`
	Account string    `json:"partnerAccount"`
	Listing string    `json:"propertyId"`
	Room    string    `json:"roomId"`
	Thread  string    `json:"threadId"`
	After   int64     `json:"after"`
}
type GuestPage struct {
	More bool `json:"more"`
	GuestRead
	Participant string        `json:"participantId"`
	Reference   string        `json:"reference"`
	Messages    []GuestRecord `json:"messages"`
}
type GuestRecord struct {
	Position    int64     `json:"position"`
	ID          string    `json:"messageId"`
	Revision    int64     `json:"revision"`
	Author      string    `json:"author"`
	SentAt      time.Time `json:"sentAt"`
	ReplyUntil  time.Time `json:"replyUntil"`
	RetainUntil time.Time `json:"retainUntil"`
	Body        string    `json:"body"`
	File        []byte    `json:"file,omitempty"`
}

func (r GuestRead) Fetch(ctx context.Context, client *http.Client, endpoint, token string, files bool) (GuestPage, error) {
	invalid := errors.New("unverified conversation page")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return GuestPage{}, invalid
	}
	q := req.URL.Query()
	q.Set("operation", string(b.OpMessages))
	q.Set("channel", string(r.Channel))
	q.Set("partnerAccount", r.Account)
	q.Set("propertyId", r.Listing)
	q.Set("roomId", r.Room)
	q.Set("threadId", r.Thread)
	q.Set("after", strconv.FormatInt(r.After, 10))
	q.Set("includeFiles", strconv.FormatBool(files))
	q.Set("limit", "50")
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	res, err := client.Do(req)
	if err != nil {
		return GuestPage{}, invalid
	}
	defer res.Body.Close()
	const maxPage = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxPage+1))
	var page GuestPage
	if err != nil || res.StatusCode != http.StatusOK || len(raw) > maxPage || !singleJSON(raw, &page) ||
		r != page.GuestRead || page.Messages == nil || len(page.Messages) == 0 && page.More || len(page.Messages) > 50 || page.Participant == "" {
		return GuestPage{}, invalid
	}
	for i, m := range page.Messages {
		if m.Position <= 0 || m.Position != r.After+int64(i)+1 || m.File != nil && !files {
			return GuestPage{}, invalid
		}
	}
	return page, nil
}
