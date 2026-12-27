package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const recoverPath = "/api/v1/direct/recover"

func (f *directFixture) recoveryCode(id string) string {
	f.t.Helper()
	r := f.do("POST", directPath+"/"+id+"/recovery", map[string]string{"action": "issue"}, "", f.guest, 200)
	var v recoveryResult
	decodeSchedulingResponse(f.t, r, &v)
	if v.ID != id || !validToken(v.Code) || v.Until == nil || v.Until.After(time.Now().Add(90*24*time.Hour)) || !strings.Contains(r.Header().Get("Cache-Control"), "no-store") {
		f.t.Fatal("missing code, expiry or cache policy")
	}
	f.expect("SELECT count(*) FROM direct_trips WHERE inquiry_id=$1 AND recovery_hash=$2", 1, id, tokenHash(v.Code))
	return v.Code
}

func TestDirectRecovery(t *testing.T) {
	f := newDirectFixture(t, nil)
	pilot := f.trip("", f.sample)
	f.sample.ID = reservationID(1229)
	issue := map[string]string{"action": "issue"}
	f.do("POST", directPath+"/"+pilot.ID+"/recovery", issue, "", f.guest, 404)
	f.native(casaID)
	trip := f.trip("", f.sample)
	path := directPath + "/" + trip.ID
	f.do("POST", path+"/recovery", issue, "", f.otherGuest, 404)
	f.do("POST", path+"/recovery", issue, f.manager, map[string]string{"X-Reve-Profile": f.admin}, 404)
	receive := func(code string, header map[string]string, status int) {
		f.t.Helper()
		r := f.do("POST", recoverPath, map[string]string{"code": code}, "", header, status)
		if strings.Contains(r.Body.String(), code) {
			t.Fatal("echoed recovery code")
		}
	}
	replaced := f.recoveryCode(trip.ID)
	code := f.recoveryCode(trip.ID)
	receive(replaced, f.otherGuest, 404)
	receive(code, f.guest, 409)
	f.do("POST", path+"/recovery", map[string]string{"action": "revoke"}, "", f.guest, 200)
	receive(code, f.otherGuest, 404)
	expired := f.recoveryCode(trip.ID)
	f.exec("UPDATE direct_trips SET recovery_until=now()-interval '1 day' WHERE inquiry_id=$1", trip.ID)
	receive(expired, f.otherGuest, 404)
	code = f.recoveryCode(trip.ID)
	receive(code, f.otherGuest, 200)
	receive(code, f.otherGuest, 404)
	f.do("GET", path, nil, "", f.guest, 404)
	f.do("POST", path, directCommand{Action: "message", Body: "old browser", ID: reservationID(1230)}, "", f.guest, 404)
	f.do("GET", path, nil, "", f.otherGuest, 200)
	f.do("GET", directPath+"/"+pilot.ID, nil, "", f.otherGuest, 404)
	if f.trip(pilot.ID, nil).ID != pilot.ID {
		t.Fatal("lost unrelated trip")
	}
	f.expect("SELECT count(*) FROM direct_access_events WHERE action='recover'", 1)
	f.expect("SELECT count(*) FROM booking_inquiries WHERE state='request'", 2)
}

func TestDirectRecoveryCompetition(t *testing.T) {
	f := newDirectFixture(t, nil)
	f.native(villaID)
	trip := f.trip("", f.sample)
	code := f.recoveryCode(trip.ID)
	f.do("DELETE", "/api/v1/direct/session", nil, "", f.guest, 204)
	cookie := f.do("POST", "/api/v1/direct/session", nil, "", nil, 204).Result().Cookies()[0]
	clients := []map[string]string{f.otherGuest, {"Cookie": cookie.Name + "=" + cookie.Value}}
	h := (&app{db: f.db}).handler()
	body, err := json.Marshal(map[string]string{"code": code})
	f.check(err)
	start := make(chan struct{})
	type reply struct{ who, status int }
	done := make(chan reply, 2)
	for i, c := range clients {
		go func() {
			r := httptest.NewRequest("POST", recoverPath, bytes.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Cookie", c["Cookie"])
			w := httptest.NewRecorder()
			<-start
			h.ServeHTTP(w, r)
			done <- reply{i, w.Code}
		}()
	}
	close(start)
	a, b := <-done, <-done
	if a.status > b.status {
		a, b = b, a
	}
	if a.status != 200 || b.status != 404 {
		t.Fatal(a.status, b.status)
	}
	f.do("GET", directPath+"/"+trip.ID, nil, "", clients[a.who], 200)
	f.do("GET", directPath+"/"+trip.ID, nil, "", clients[b.who], 404)
	f.expect("SELECT count(*) FROM direct_access_events WHERE action='recover'", 1)
}
