package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type testStore struct {
	keys  []string
	mu    sync.Mutex
	files map[string][]byte
}

func (s *testStore) remove(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.files, key)
	return nil
}

func (s *testStore) put(_ context.Context, key, _ string, body io.ReadSeeker, length int64) error {
	content, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	if int64(len(content)) != length {
		return fmt.Errorf("received %d of %d bytes", len(content), length)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.files == nil {
		s.files = make(map[string][]byte)
	}
	s.files[key] = content
	return nil
}

func (s *testStore) open(_ context.Context, key, byteRange string, head bool) (storedObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, key)
	if content, exists := s.files[key]; exists {
		length := int64(len(content))
		return storedObject{length: &length, body: io.NopCloser(bytes.NewReader(content))}, nil
	}
	length := int64(5)
	if head {
		return storedObject{length: &length}, nil
	}
	if byteRange == "bytes=0-1" {
		length = 2
		return storedObject{length: &length, contentRange: "bytes 0-1/5", body: io.NopCloser(strings.NewReader("ph"))}, nil
	}
	return storedObject{length: &length, body: io.NopCloser(strings.NewReader("photo"))}, nil
}

func workspaceTestDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("REVE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set REVE_TEST_DATABASE_URL to exercise the PostgreSQL workspace")
	}
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	base := db
	schema := "test_" + fmt.Sprintf("%x", randBytes()[:8])
	if _, err := db.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := base.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	scoped, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(scoped.Close)
	return scoped
}

type workspaceTestRequest func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder

func workspaceTestRequester(t *testing.T, handler http.Handler) workspaceTestRequest {
	return func(method, path string, body any, key string, headers map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		var requestBody []byte
		contentType := "application/json"
		if raw, ok := body.([]byte); ok {
			requestBody = raw
			contentType = "application/octet-stream"
		} else if body != nil {
			var err error
			requestBody, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(requestBody))
		if body != nil {
			r.Header.Set("Content-Type", contentType)
		}
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		for name, value := range headers {
			r.Header.Set(name, value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d [%s]", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
}

func workspaceTestSignIn(t *testing.T, do workspaceTestRequest, password string) func(string) string {
	return func(email string) string {
		t.Helper()
		w := do("POST", "/api/v1/native/session", map[string]string{"email": email, "password": password}, "", nil, 201)
		var session sessionResult
		if err := json.NewDecoder(w.Body).Decode(&session); err != nil || !validToken(session.Token) {
			t.Fatal("native sign-in did not return a valid session")
		}
		return session.Token
	}
}

func TestWorkspace(t *testing.T) {
	db := workspaceTestDatabase(t)
	ctx := t.Context()
	password := token()

	for range 2 {
		if err := migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := seed(ctx, db, password); err != nil {
			t.Fatal(err)
		}
	}
	const (
		casaChat     = "30000000-0000-4000-8000-000000000001"
		villaChat    = "30000000-0000-4000-8000-000000000002"
		propertyChat = "30000000-0000-4000-8000-000000000003"
		casaPhoto    = "40000000-0000-4000-8000-000000000001"
		villaPhoto   = "40000000-0000-4000-8000-000000000002"
	)
	_, err := db.Exec(ctx, `INSERT INTO conversations (id,property_id,job_id,subject) VALUES
		($1,$4,$6,'Casa job'),($2,$5,$7,'Villa job'),($3,$4,NULL,'Casa property')`,
		casaChat, villaChat, propertyChat, casaID, villaID, casaJob, villaJob)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO media (id,property_id,job_id,object_key,content_type) VALUES
		($1,$3,$5,'casa/example.jpg','image/jpeg'),($2,$4,$6,'villa/example.jpg','image/jpeg')`,
		casaPhoto, villaPhoto, casaID, villaID, casaJob, villaJob)
	if err != nil {
		t.Fatal(err)
	}
	files := t.TempDir()
	if err := os.WriteFile(filepath.Join(files, "index.html"), []byte("<title>Reve</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	objects := &testStore{}
	handler := (&app{db: db, objects: objects, webDir: files, pushEnabled: true}).handler()
	do := workspaceTestRequester(t, handler)
	signIn := workspaceTestSignIn(t, do, password)
	get := func(path, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		return do("GET", path, nil, key, nil, status)
	}
	propertyIDs := func(key string, want []string) {
		t.Helper()
		w := get("/api/v1/properties", key, 200)
		var records []property
		if err := json.NewDecoder(w.Body).Decode(&records); err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, record := range records {
			ids = append(ids, record.ID)
		}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("properties = %v, want %v", ids, want)
		}
	}
	jobIDs := func(key, path string, want []string) {
		t.Helper()
		w := get("/api/v1/jobs"+path, key, 200)
		var records []job
		if err := json.NewDecoder(w.Body).Decode(&records); err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, record := range records {
			ids = append(ids, record.ID)
		}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("jobs = %v, want %v", ids, want)
		}
	}

	for _, path := range []string{"/", "/stays", "/stays/property/palma", "/living", "/living/property/mare", "/properties", "/properties/property/1022", "/contacto", "/sign-in"} {
		get(path, "", 200)
	}
	get("/api/v1/properties", "", 401)
	get("/workspace/jobs/"+casaJob, "", 200)
	get("/workspace/stock", "", 200)
	get("/api/v1/jobs", "", 401)
	manager := signIn("manager@example.test")
	propertyIDs(manager, []string{casaID, villaID})
	jobIDs(manager, "", []string{casaJob, villaJob})
	get("/api/v1/conversations/"+casaChat, manager, 200)
	get("/api/v1/conversations/"+propertyChat, manager, 200)
	get("/api/v1/conversations/"+villaChat, manager, 200)

	for _, test := range []struct {
		email, property, job, photo, deniedProperty, deniedJob, deniedPhoto, deniedChat string
	}{
		{"ines@example.test", casaID, casaJob, casaPhoto, villaID, villaJob, villaPhoto, villaChat},
		{"mateo@example.test", casaID, casaJob, casaPhoto, villaID, villaJob, villaPhoto, villaChat},
		{"elena@example.test", villaID, villaJob, villaPhoto, casaID, casaJob, casaPhoto, casaChat},
		{"lucia@example.test", villaID, villaJob, villaPhoto, casaID, casaJob, casaPhoto, casaChat},
	} {
		key := signIn(test.email)
		propertyIDs(key, []string{test.property})
		jobIDs(key, "", []string{test.job})
		jobIDs(key, "?propertyId="+test.deniedProperty, []string{})
		get("/api/v1/properties/"+test.property, key, 200)
		get("/api/v1/properties/"+test.deniedProperty, key, 404)
		get("/api/v1/jobs/"+test.job, key, 200)
		get("/api/v1/jobs/"+test.deniedJob, key, 404)
		get("/api/v1/conversations/"+test.deniedChat, key, 404)
		count := len(objects.keys)
		get("/api/v1/media/"+test.deniedPhoto, key, 404)
		if len(objects.keys) != count {
			t.Fatal("unauthorized request reached object storage")
		}
		w := do("GET", "/api/v1/media/"+test.photo, nil, key, map[string]string{"Range": "bytes=0-1"}, 206)
		if w.Body.String() != "ph" || w.Header().Get("Content-Range") != "bytes 0-1/5" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("media range did not return private partial content")
		}
		w = do("HEAD", "/api/v1/media/"+test.photo, nil, key, nil, 200)
		if w.Body.Len() != 0 || w.Header().Get("Content-Length") != "5" {
			t.Fatal("media HEAD did not return resource metadata")
		}
	}

	owner := signIn("ines@example.test")
	get("/api/v1/conversations/"+propertyChat, owner, 200)
	get("/api/v1/conversations/"+casaChat, owner, 404)
	worker := signIn("mateo@example.test")
	get("/api/v1/conversations/"+casaChat, worker, 200)
	get("/api/v1/conversations/"+propertyChat, worker, 404)

	browser := do("POST", "/api/v1/session", map[string]string{"email": "mateo@example.test", "password": password}, "", nil, 201)
	cookies := browser.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode ||
		strings.Contains(browser.Body.String(), "token") {
		t.Fatal("browser login did not keep the token in a secure HttpOnly cookie")
	}
	headers := map[string]string{"Cookie": cookies[0].Name + "=" + cookies[0].Value}
	do("GET", "/api/v1/session", nil, "", headers, 200)
	do("DELETE", "/api/v1/session", nil, "", map[string]string{"Cookie": headers["Cookie"], "Sec-Fetch-Site": "cross-site"}, 403)
	do("DELETE", "/api/v1/session", nil, "", headers, 204)
	do("GET", "/api/v1/session", nil, "", headers, 401)

	input := map[string]string{"email": "newworker@example.test", "role": "worker", "propertyId": casaID}
	do("POST", "/api/v1/invitations", input, owner, nil, 403)
	do("POST", "/api/v1/invitations", input, worker, nil, 403)
	invite := func(input map[string]string, key string) invitation {
		t.Helper()
		w := do("POST", "/api/v1/invitations", input, key, nil, 201)
		var result invitation
		if err := json.NewDecoder(w.Body).Decode(&result); err != nil || !validToken(result.Token) {
			t.Fatal("invitation response invalid")
		}
		return result
	}
	code := invite(input, manager)
	accepted := map[string]string{"token": code.Token, "name": "New Worker", "password": password}
	do("POST", "/api/v1/invitations/accept", accepted, "", nil, 204)
	do("POST", "/api/v1/invitations/accept", accepted, "", nil, 400)
	unassigned := signIn("newworker@example.test")
	propertyIDs(unassigned, []string{})
	jobIDs(unassigned, "", []string{})
	get("/api/v1/jobs/"+casaJob, unassigned, 404)
	get("/api/v1/conversations/"+casaChat, unassigned, 404)
	get("/api/v1/media/"+casaPhoto, unassigned, 404)

	operatorInvite, err := issueInvitation(ctx, db, "secondmanager@example.test", "manager", casaID, nil)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("麗", 158) + "𠮷"
	acceptManager := map[string]string{"token": operatorInvite.Token, "name": name + "a", "password": password}
	do("POST", "/api/v1/invitations/accept", acceptManager, "", nil, 400)
	acceptManager["name"] = name
	do("POST", "/api/v1/invitations/accept", acceptManager, "", nil, 204)
	limitedManager := signIn("secondmanager@example.test")
	propertyIDs(limitedManager, []string{casaID})
	get("/api/v1/jobs/"+villaJob, limitedManager, 404)
	input["propertyId"] = villaID
	do("POST", "/api/v1/invitations", input, limitedManager, nil, 404)
	input["role"] = "manager"
	do("POST", "/api/v1/invitations", input, manager, nil, 400)

	input = map[string]string{"email": "ines@example.test", "role": "owner", "propertyId": villaID}
	newProperty := invite(input, manager)
	change := map[string]string{"token": newProperty.Token, "password": "incorrect-password"}
	do("POST", "/api/v1/invitations/accept", change, "", nil, 400)
	propertyIDs(owner, []string{casaID})
	change["name"] = name + "a" // Existing accounts keep their current name.
	change["password"] = password
	do("POST", "/api/v1/invitations/accept", change, "", nil, 204)
	propertyIDs(owner, []string{casaID, villaID})

	expired := invite(input, manager)
	if _, err := db.Exec(ctx, `UPDATE invitations SET expires_at = now() WHERE token_hash = $1`, tokenHash(expired.Token)); err != nil {
		t.Fatal(err)
	}
	change["token"] = expired.Token
	do("POST", "/api/v1/invitations/accept", change, "", nil, 400)

	otherWorker := signIn("lucia@example.test")
	verifyScheduling(t, do, manager, limitedManager, worker, owner, unassigned, otherWorker)
	verifyJobWork(t, do, handler, db, objects, manager, worker, otherWorker)
	verifyJobSupplies(t, do, manager, worker, owner, otherWorker)
	verifyJobVisit(t, do, handler, manager, worker, otherWorker)
	verifyGuestCheckout(t, do, manager, worker, otherWorker, unassigned)
	verifyCleaningTurnover(t, do, manager, worker, otherWorker, unassigned)
	verifyGuestCheckin(t, do, db, manager, worker, otherWorker)
	otherOwner := signIn("elena@example.test")
	verifySpending(t, handler, do, manager, limitedManager, worker, owner, otherOwner)
	verifyApprovalRules(t, handler, do, manager, worker, owner, otherOwner)
	verifyPropertyActivity(t, handler, do, manager, limitedManager, worker, owner, otherOwner)
	verifyNotifications(t, db, do, manager, worker, owner, otherOwner, func() string { return signIn("ines@example.test") })
	verifyChat(t, db, handler, do, manager, limitedManager, worker, otherWorker, signIn("ines@example.test"), otherOwner, casaChat, propertyChat, villaChat)
}
