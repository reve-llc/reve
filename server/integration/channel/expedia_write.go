package channel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	b "github.com/reve-llc/reve/server/integration"
)

// Normalized free adapter contract, separate from partner-native wire formats.
// A confirmed receipt must identify the exact immutable payload.
type ExpediaWrite struct {
	ID         string       `json:"operationId"`
	Operation  b.Operation  `json:"operation"`
	Account    string       `json:"partnerAccount"`
	Property   string       `json:"propertyId"`
	Allocation string       `json:"allocationId"`
	Type       string       `json:"roomTypeId"`
	Plan       *ExpediaPlan `json:"ratePlan,omitempty"`
	Amount     int64        `json:"amountMinor,omitempty"`
	Arrival    string       `json:"arrival,omitempty"`
	Departure  string       `json:"departure,omitempty"`
	Thread     string       `json:"threadId,omitempty"`
	Reference  string       `json:"reference,omitempty"`
	Text       string       `json:"text,omitempty"`
}

type ExpediaReceipt struct {
	ID        string      `json:"operationId"`
	Operation b.Operation `json:"operation"`
	Hash      string      `json:"requestHash"`
	State     string      `json:"state"`
	Receipt   string      `json:"receipt"`
}

func (w ExpediaWrite) Hash() []byte {
	data, _ := json.Marshal(w)
	sum := sha256.Sum256(data)
	return sum[:]
}

// Never retry an uncertain write. Subsequent requests are GETs by operation
// ID only. The caller pins the destination and checks fresh authorization.
func (w ExpediaWrite) Submit(ctx context.Context, client *http.Client, endpoint, token string, check bool, hash []byte) string {
	op, method := b.OpOperationStatus, http.MethodGet
	var body io.Reader
	if !check {
		op, method = w.Operation, http.MethodPost
		data, _ := json.Marshal(w)
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return ""
	}
	q := req.URL.Query()
	q.Set("operation", string(op))
	q.Set("operationId", w.ID)
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if !check {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", w.ID)
		req.GetBody = nil
	}
	res, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	const limit = 8192
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var r ExpediaReceipt
	if err != nil || res.StatusCode != http.StatusOK || len(raw) > limit || !singleJSON(raw, &r) || r.ID != w.ID || r.Operation != w.Operation || r.Hash != hex.EncodeToString(hash) || r.State != "confirmed" {
		return ""
	}
	return r.Receipt
}
