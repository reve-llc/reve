package main

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type app struct {
	sendContact func(*http.Request, contactInquiry) error
	db          *pgxpool.Pool
	objects     objectStore
	localHTTP   bool
	pushEnabled bool
	webDir      string
	google      *googleSignIn
	scheduler   *scheduleTrigger
}

type accountHandler func(http.ResponseWriter, *http.Request, user)

func (a *app) requireAccount(next accountHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, expiresAt, err := a.authenticate(r)
		if err == nil {
			if bindErr := a.bindWorkspace(r, &account); bindErr != nil {
				if errors.Is(bindErr, pgx.ErrNoRows) {
					writeError(w, 403, "Workspace access changed. Refresh to continue.")
				} else {
					serverError(w, bindErr)
				}
				return
			}
		}
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			writeError(w, http.StatusUnauthorized, "Sign in to continue.")
		case err != nil:
			serverError(w, err)
		case account.Role == "inspector" && !inspectionRoute(r.Pattern):
			missing(w)
		case r.Header.Get("X-Reve-Profile") != "" && r.Header.Get("X-Reve-Profile") != account.ID:
			writeError(w, http.StatusConflict, "Your workspace changed. Reload this page to continue.")
		default:
			if err := a.renewSession(w, r, expiresAt); err != nil {
				serverError(w, err)
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" {
				family, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v1/"), "/")
				switch family {
				case "finance":
					// The command determines whether this is a charge discussion.
				case "stock", "fulfillment", "pocket-money", "workday":
					// Checked under the company lock, after replay detection.
				case "session", "native", "workspace", "notifications", "push-device":
					// Session and navigation controls remain usable.
				default:
					spending := family == "spending-requests" || strings.Contains(r.Pattern, "/supplies/photo") && r.URL.Query().Get("kind") == "receipt"
					if err := checkWorkday(r.Context(), a.db, account.loginID, spending); err != nil {
						writeRecord(w, nil, err)
						return
					}
				}
			}
			next(w, r, account)
		}
	}
}

func (a *app) handler() http.Handler {
	api := http.NewServeMux()
	for _, family := range []string{"stock", "fulfillment", "workday", "pocket-money"} {
		handler := a.requireAccount(a.stockEndpoint(family))
		api.HandleFunc("GET /api/v1/"+family, handler)
		api.HandleFunc("POST /api/v1/"+family, handler)
	}
	api.HandleFunc("GET /api/v1/workspace", a.requireAccount(a.workspace))
	api.HandleFunc("PUT /api/v1/workspace/favorites", a.requireAccount(a.workspace))
	api.HandleFunc("GET /api/v1/workspace/{kind}", a.requireAccount(a.workspaceRecords))
	api.HandleFunc("GET /api/v1/contact", a.contact)
	api.HandleFunc("POST /api/v1/contact", a.contact)
	api.HandleFunc("GET /api/v1/direct/listings", a.publicListings)
	api.HandleFunc("GET /api/v1/direct/photos/{id}", a.publicListingPhoto)
	api.HandleFunc("GET /api/v1/booking/listings", a.requireAccount(a.propertyListing))
	api.HandleFunc("POST /api/v1/booking/listings", a.requireAccount(a.propertyListing))
	api.HandleFunc("POST /api/v1/booking/listings/photos", a.requireAccount(a.uploadListingPhoto))
	api.HandleFunc("GET /api/v1/booking/listings/photos/{id}", a.requireAccount(a.listingPhoto))
	api.HandleFunc("GET /api/v1/direct/search", a.directSearch)
	api.HandleFunc("POST /api/v1/direct/session", a.directSession)
	api.HandleFunc("DELETE /api/v1/direct/session", a.directSession)
	api.HandleFunc("POST /api/v1/direct/recover", a.recoverTrip)
	api.HandleFunc("POST /api/v1/direct/trips/{id}/recovery", a.tripRecovery)
	api.HandleFunc("POST /api/v1/direct/trips/{id}/quote", a.tripChangeQuote)
	api.HandleFunc("GET /api/v1/direct/trips", a.directTrips)
	api.HandleFunc("POST /api/v1/direct/trips", a.directTrips)
	api.HandleFunc("GET /api/v1/direct/trips/{id}", a.directTrips)
	api.HandleFunc("POST /api/v1/direct/trips/{id}", a.directTrips)
	api.HandleFunc("GET /api/v1/direct/trips/{id}/files/{file}", a.directTrips)
	api.HandleFunc("GET /api/v1/direct/trips/{id}/cases/{case}/{kind}/{file}", a.directTrips)
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/beds24", a.requireAccount(a.bedsSettings))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/beds24", a.requireAccount(a.bedsSettings))
	api.HandleFunc("POST /api/v1/booking/beds24/{mapping}/webhook", a.bedsWebhook)
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/host", a.requireAccount(a.bookingHost))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/host", a.requireAccount(a.bookingHost))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/email", a.requireAccount(a.bookingEmail))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/email", a.requireAccount(a.bookingEmail))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/email/files/{file}", a.requireAccount(a.bookingEmail))
	api.HandleFunc("POST /api/v1/booking/email/{id}", a.receiveEmail)
	api.HandleFunc("GET /api/v1/booking/stays", a.requireAccount(a.stayWorkspace))
	api.HandleFunc("GET /api/v1/booking/stays/{id}", a.requireAccount(a.stayWorkspace))
	api.HandleFunc("GET /api/v1/booking/cases", a.requireAccount(a.guestCases))
	api.HandleFunc("POST /api/v1/booking/cases", a.requireAccount(a.guestCases))
	api.HandleFunc("GET /api/v1/booking/cases/{id}", a.requireAccount(a.guestCases))
	api.HandleFunc("POST /api/v1/booking/cases/{id}", a.requireAccount(a.guestCases))
	api.HandleFunc("GET /api/v1/booking/cases/{id}/photos/{photo}", a.requireAccount(a.guestCases))
	api.HandleFunc("GET /api/v1/booking/reviews", a.requireAccount(a.guestReviews))
	api.HandleFunc("POST /api/v1/booking/reviews", a.requireAccount(a.guestReviews))
	api.HandleFunc("GET /api/v1/booking/reviews/{id}", a.requireAccount(a.guestReviews))
	api.HandleFunc("POST /api/v1/booking/reviews/{id}", a.requireAccount(a.guestReviews))
	api.HandleFunc("GET /api/v1/booking/guest-inbox", a.requireAccount(a.guestInbox))
	api.HandleFunc("POST /api/v1/booking/guest-inbox", a.requireAccount(a.guestInbox))
	api.HandleFunc("GET /api/v1/booking/guest-inbox/{id}", a.requireAccount(a.guestInbox))
	api.HandleFunc("POST /api/v1/booking/guest-inbox/{id}", a.requireAccount(a.guestInbox))
	api.HandleFunc("GET /api/v1/booking/guest-inbox/{id}/files/{file}", a.requireAccount(a.guestInbox))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/browser", a.requireAccount(a.browserSettings))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/browser", a.requireAccount(a.browserSettings))
	api.HandleFunc("POST /api/v1/booking/browser/{id}", a.browserTask)
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/listing-export", a.requireAccount(a.exportSettings))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/listing-export", a.requireAccount(a.exportSettings))
	api.HandleFunc("POST /api/v1/booking/listing-export/{id}", a.readListingExport)
	api.HandleFunc("GET /api/v1/booking/capabilities", a.requireAccount(bookingCapabilities))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/guest-rules", a.requireAccount(a.guestAutomation))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/guest-rules", a.requireAccount(a.guestAutomation))
	api.HandleFunc("GET /api/v1/booking/cases/{id}/{view}", a.requireAccount(a.caseRecords))
	api.HandleFunc("POST /api/v1/booking/cases/{id}/{view}", a.requireAccount(a.caseRecords))
	api.HandleFunc("GET /api/v1/booking/cases/{id}/{view}/{kind}/{file}", a.requireAccount(a.caseRecords))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/operations", a.requireAccount(a.reservationOperations))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/operations", a.requireAccount(a.reservationOperations))
	api.HandleFunc("GET /api/v1/schedule-notifications", a.requireAccount(a.scheduleNotifications))
	api.HandleFunc("GET /api/v1/inspections", a.requireAccount(a.inspections))
	api.HandleFunc("POST /api/v1/inspections", a.requireAccount(a.inspections))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/sync", a.requireAccount(a.bookingSync))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/sync", a.requireAccount(a.bookingSync))
	api.HandleFunc("POST /api/v1/booking/webhooks/{id}", a.bookingWebhook)
	api.HandleFunc("GET /api/v1/booking/alerts", a.requireAccount(a.bookingAlerts))
	api.HandleFunc("GET /api/v1/booking/accounts", a.requireAccount(a.bookingAccounts))
	api.HandleFunc("POST /api/v1/booking/accounts", a.requireAccount(a.bookingAccounts))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/policy", a.requireAccount(a.bookingPolicy))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/policy", a.requireAccount(a.bookingPolicy))
	api.HandleFunc("GET /api/v1/booking/accounts/{id}/calendars", a.requireAccount(a.bookingCalendars))
	api.HandleFunc("POST /api/v1/booking/accounts/{id}/calendars", a.requireAccount(a.bookingCalendars))
	api.HandleFunc("GET /api/v1/calendar/{token}", a.exportCalendar)
	api.HandleFunc("GET /api/v1/booking/finance", a.requireAccount(a.bookingFinance))
	api.HandleFunc("GET /api/v1/finance", a.requireAccount(a.finance))
	api.HandleFunc("POST /api/v1/finance", a.requireAccount(a.finance))
	authSlots := make(chan struct{}, 8)
	limitAuth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			select {
			case authSlots <- struct{}{}:
				defer func() { <-authSlots }()
				next(w, r)
			default:
				w.Header().Set("Retry-After", "2")
				writeError(w, http.StatusTooManyRequests, "Too many requests. Try again shortly.")
			}
		}
	}
	api.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if err := a.db.Ping(r.Context()); err != nil {
			writeError(w, http.StatusServiceUnavailable, "Database is unavailable.")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	api.HandleFunc("POST /api/v1/session", limitAuth(a.startSession))
	api.HandleFunc("POST /api/v1/native/session", limitAuth(a.startSession))
	api.HandleFunc("GET /api/v1/session", a.requireAccount(a.getSession))
	api.HandleFunc("DELETE /api/v1/session", a.endSession)
	api.HandleFunc("POST /api/v1/session/role", a.requireAccount(a.switchRole))
	api.HandleFunc("POST /api/v1/native/session/role", a.requireAccount(a.switchRole))
	api.HandleFunc("GET /api/v1/session/google", a.googleSignInStatus)
	api.HandleFunc("POST /api/v1/session/google", limitAuth(a.startGoogleSignIn))
	api.HandleFunc("GET /api/v1/session/google/callback", a.finishGoogleSignIn)
	api.HandleFunc("POST /api/v1/session/google/link", limitAuth(a.startSession))
	api.HandleFunc("GET /api/v1/device-accounts", a.requireAccount(a.deviceAccounts))
	api.HandleFunc("POST /api/v1/device-accounts", a.requireAccount(a.issueDeviceCode))
	api.HandleFunc("POST /api/v1/device-accounts/{id}/invitation", a.requireAccount(a.issueDeviceCode))
	api.HandleFunc("DELETE /api/v1/device-accounts/{id}/access", a.requireAccount(a.issueDeviceCode))
	api.HandleFunc("POST /api/v1/session/invitation", limitAuth(a.redeemDeviceCode))
	api.HandleFunc("POST /api/v1/native/session/invitation", limitAuth(a.redeemDeviceCode))
	api.HandleFunc("POST /api/v1/invitations", a.requireAccount(a.createInvitation))
	api.HandleFunc("POST /api/v1/invitations/accept", limitAuth(a.acceptInvitation))
	api.HandleFunc("GET /api/v1/notifications", a.requireAccount(a.listNotifications))
	api.HandleFunc("GET /api/v1/notifications/{id}", a.requireAccount(a.getNotification))
	api.HandleFunc("PUT /api/v1/notifications/{id}/read", a.requireAccount(a.readNotification))
	api.HandleFunc("PUT /api/v1/push-device", a.requireAccount(a.registerPushDevice))
	api.HandleFunc("DELETE /api/v1/push-device", a.requireAccount(a.removePushDevice))
	api.HandleFunc("GET /api/v1/properties/{id}/notification-preferences", a.requireAccount(a.getNotificationPreferences))
	api.HandleFunc("PUT /api/v1/properties/{id}/notification-preferences", a.requireAccount(a.setNotificationPreferences))
	api.HandleFunc("GET /api/v1/properties", a.requireAccount(a.listProperties))
	api.HandleFunc("GET /api/v1/properties/{id}", a.requireAccount(a.getProperty))
	api.HandleFunc("GET /api/v1/properties/{id}/inventory", a.requireAccount(a.inventory))
	api.HandleFunc("POST /api/v1/properties/{id}/inventory", a.requireAccount(a.inventory))
	api.HandleFunc("GET /api/v1/properties/{id}/reservations", a.requireAccount(a.reservations))
	api.HandleFunc("POST /api/v1/properties/{id}/reservations", a.requireAccount(a.reservations))
	api.HandleFunc("GET /api/v1/properties/{id}/activity", a.requireAccount(a.propertyActivity))
	api.HandleFunc("POST /api/v1/properties/{id}/income-receipts", a.requireAccount(a.createIncomeReceipt))
	api.HandleFunc("GET /api/v1/income-receipts/{id}", a.requireAccount(a.getIncomeReceipt))
	api.HandleFunc("POST /api/v1/income-receipts/{id}/corrections", a.requireAccount(a.correctIncomeReceipt))
	api.HandleFunc("GET /api/v1/properties/{id}/workers", a.requireAccount(a.listPropertyWorkers))
	api.HandleFunc("GET /api/v1/properties/{id}/checklist-settings/{service}", a.requireAccount(a.getPropertyChecklistSettings))
	api.HandleFunc("PUT /api/v1/properties/{id}/checklist-settings/{service}", a.requireAccount(a.savePropertyChecklistSettings))
	api.HandleFunc("GET /api/v1/properties/{id}/approval-rules", a.requireAccount(a.listApprovalRules))
	api.HandleFunc("PUT /api/v1/properties/{id}/approval-rules", a.requireAccount(a.saveApprovalRule))
	api.HandleFunc("DELETE /api/v1/properties/{id}/approval-rules/{ruleId}", a.requireAccount(a.deleteApprovalRule))
	api.HandleFunc("PUT /api/v1/jobs/{id}/assignment", a.requireAccount(a.assignJob))
	api.HandleFunc("GET /api/v1/job-profiles/workers", a.requireAccount(a.profileWorkers))
	api.HandleFunc("GET /api/v1/job-profiles", a.requireAccount(a.listJobProfiles))
	api.HandleFunc("PUT /api/v1/job-profiles", a.requireAccount(a.saveJobProfile))
	api.HandleFunc("GET /api/v1/properties/{id}/automation", a.requireAccount(a.getAutomation))
	api.HandleFunc("PUT /api/v1/properties/{id}/automation", a.requireAccount(a.saveAutomation))
	api.HandleFunc("GET /api/v1/checklist-templates", a.requireAccount(a.listChecklistTemplates))
	api.HandleFunc("POST /api/v1/checklist-templates", a.requireAccount(a.createChecklistTemplate))
	api.HandleFunc("POST /api/v1/checklist-templates/{id}/versions", a.requireAccount(a.publishChecklistVersion))
	api.HandleFunc("GET /api/v1/jobs", a.requireAccount(a.listJobs))
	api.HandleFunc("POST /api/v1/jobs", a.requireAccount(a.scheduleJob))
	api.HandleFunc("GET /api/v1/jobs/{id}", a.requireAccount(a.getJob))
	api.HandleFunc("POST /api/v1/jobs/{id}/visit", a.requireAccount(a.recordJobVisit))
	api.HandleFunc("POST /api/v1/jobs/{id}/supplies", a.requireAccount(a.updateJobSupplies))
	api.HandleFunc("PUT /api/v1/jobs/{id}/supplies/photo/{operation}", a.requireAccount(a.uploadFulfillmentPhoto))
	api.HandleFunc("GET /api/v1/jobs/{id}/work", a.requireAccount(a.getJobWork))
	api.HandleFunc("POST /api/v1/jobs/{id}/work", a.requireAccount(a.updateJobWork))
	api.HandleFunc("PUT /api/v1/jobs/{id}/work/reference", a.requireAccount(a.selectWalkthrough))
	api.HandleFunc("GET /api/v1/jobs/{id}/work/reference/{media}", a.requireAccount(a.getWalkthroughExample))
	api.HandleFunc("PUT /api/v1/jobs/{id}/work/evidence/{operation}", a.requireAccount(a.uploadJobEvidence))
	api.HandleFunc("GET /api/v1/spending-requests", a.requireAccount(a.listSpendingRequests))
	api.HandleFunc("POST /api/v1/spending-requests", a.requireAccount(a.createSpendingRequest))
	api.HandleFunc("GET /api/v1/spending-requests/{id}", a.requireAccount(a.getSpendingRequest))
	api.HandleFunc("POST /api/v1/spending-requests/{id}/decision", a.requireAccount(a.decideSpendingRequest))
	api.HandleFunc("GET /api/v1/conversations", a.requireAccount(a.listConversations))
	api.HandleFunc("POST /api/v1/conversations", a.requireAccount(a.openConversation))
	api.HandleFunc("GET /api/v1/conversations/{id}", a.requireAccount(a.getConversation))
	api.HandleFunc("GET /api/v1/conversations/{id}/messages", a.requireAccount(a.listChatMessages))
	api.HandleFunc("POST /api/v1/conversations/{id}/messages", a.requireAccount(a.sendChatMessage))
	api.HandleFunc("PUT /api/v1/conversations/{id}/read", a.requireAccount(a.readConversation))
	api.HandleFunc("GET /api/v1/stock/photos/{id}", a.requireAccount(a.stockPhoto))
	api.HandleFunc("GET /api/v1/media/{id}", a.requireAccount(a.getMedia))
	api.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { missing(w) })

	origin := http.NewCrossOriginProtection()
	origin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "Use the same origin as the workspace.")
	}))
	mux := http.NewServeMux()
	mux.Handle("/api/", origin.Handler(api))
	if a.scheduler != nil {
		mux.HandleFunc("POST "+schedulePath, a.triggerSchedule)
	}
	if a.webDir != "" {
		mux.Handle("/", a.webHandler())
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

var legacyProperty = regexp.MustCompile(`^/propiedad/[a-z0-9-]+-([0-9]+)$`)

// Vite fingerprints generated assets. Files copied from public/ keep their original names.
var fingerprintedAsset = regexp.MustCompile(`^/assets/[^/]+-[a-zA-Z0-9_-]{8}\.[a-zA-Z0-9]+$`)

func (a *app) serveWeb(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := r.URL.Path
	switch {
	case path == "/propiedades":
		http.Redirect(w, r, "/properties", http.StatusMovedPermanently)
		return
	case path == "/nosotros", path == "/agentes", path == "/agente/andrea-soto", path == "/agente/reve-tropical":
		http.Redirect(w, r, "/contacto", http.StatusMovedPermanently)
		return
	case legacyProperty.MatchString(path):
		code := legacyProperty.FindStringSubmatch(path)[1]
		http.Redirect(w, r, "/properties/property/"+code, http.StatusMovedPermanently)
		return
	case path == "/", path == "/contacto", path == "/sign-in", path == "/join", path == "/accept-invitation", path == "/workspace",
		strings.HasPrefix(path, "/workspace/finance/"),
		path == "/workspace/bookings", strings.HasPrefix(path, "/workspace/bookings/"),
		path == "/workspace/guest-cases", strings.HasPrefix(path, "/workspace/guest-cases/"),
		path == "/workspace/guest-reviews", strings.HasPrefix(path, "/workspace/guest-reviews/"),
		path == "/workspace/booking-accounting", path == "/workspace/guest-inbox", strings.HasPrefix(path, "/workspace/guest-inbox/"),
		path == "/trips", strings.HasPrefix(path, "/trips/"), path == "/stays", path == "/living", path == "/properties",
		strings.HasPrefix(path, "/stays/property/"), strings.HasPrefix(path, "/living/property/"), strings.HasPrefix(path, "/properties/property/"),
		path == "/workspace/stock", path == "/workspace/all", path == "/workspace/settings", path == "/workspace/claims", path == "/workspace/findings", path == "/workspace/inspections", path == "/workspace/properties", path == "/workspace/jobs", path == "/workspace/notifications", path == "/workspace/chat", path == "/workspace/invitations", path == "/workspace/spending",
		strings.HasPrefix(path, "/workspace/notifications/"), strings.HasPrefix(path, "/workspace/chat/"), strings.HasPrefix(path, "/workspace/spending/"), strings.HasPrefix(path, "/workspace/income/"),
		strings.HasPrefix(path, "/workspace/properties/"), strings.HasPrefix(path, "/workspace/jobs/"):
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(a.webDir, "index.html"))
	case strings.HasPrefix(path, "/assets/"):
		if fingerprintedAsset.MatchString(path) {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if a.serveCompressed(w, r) {
			return
		}
		http.ServeFileFS(w, r, os.DirFS(a.webDir), strings.TrimPrefix(path, "/"))
	default:
		http.NotFound(w, r)
	}
}

var uuidPattern = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

func validID(value string) bool {
	return uuidPattern.MatchString(value)
}

func checkedPathID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !validID(id) {
		missing(w)
		return "", false
	}
	return id, true
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	return readJSONLimit(w, r, value, 16<<10)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Send a JSON request.")
		return false
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		writeError(w, http.StatusBadRequest, "The request body is invalid.")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Warn("could not write response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	code := map[int]string{
		400: "invalid_request", 401: "sign_in_required", 403: "access_denied",
		404: "not_found", 409: "conflict", 413: "too_large", 415: "unsupported_media",
		429: "rate_limited", 500: "server_error", 503: "unavailable",
	}[status]
	switch message {
	case "Incorrect email or password.":
		code = "invalid_credentials"
	case "Reload your current workspace.", "Reload your current workspace to continue.":
		code = "workspace_changed"
	case "The listing changed. Compare the latest revision before continuing.":
		code = "listing_changed"
	}
	if code == "" {
		code = "request_failed"
	}
	writeJSON(w, status, map[string]any{"error": message, "code": code, "params": map[string]int{"status": status}})
}

func missing(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "Record not found.")
}

func serverError(w http.ResponseWriter, err error) {
	slog.Error("request failed", "error", err)
	writeError(w, http.StatusInternalServerError, "Something went wrong. Try again.")
}
