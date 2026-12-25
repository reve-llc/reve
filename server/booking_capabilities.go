package main

import (
	"net/http"

	"github.com/reve-llc/reve/server/integration"
)

// This catalog describes the contract before connecting an account. A
// connection must supply its own scoped grants before anything can run.
func bookingCapabilities(w http.ResponseWriter, _ *http.Request, u user) {
	if u.Role != "manager" {
		missing(w)
		return
	}
	type method struct {
		Method    integration.ConnectionMethod `json:"method"`
		Available bool                         `json:"available"`
		Requires  string                       `json:"requires"`
	}
	writeJSON(w, http.StatusOK, struct {
		Operations map[integration.Operation]string `json:"operations"`
		Methods    []method                         `json:"methods"`
	}{
		Operations: integration.BookingOperations(),
		Methods: []method{
			{integration.OfficialAPI, false, "Provider approval and property grants"},
			{integration.DelegatedAPI, false, "Supported owner delegation and operation scopes"},
			{integration.Browser, false, "Explicit provider permission and owner authorization"},
			{integration.Calendar, false, "Authorized occupancy feed for the mapped unit"},
			{integration.Email, false, "Authorization for the notification source"},
			{integration.ChannelManager, false, "Provider access and Admin approval of any fees"},
			{integration.Simulation, false, "An isolated synthetic profile"},
			{integration.Native, false, "A direct Reve booking workflow"},
		},
	})
}
