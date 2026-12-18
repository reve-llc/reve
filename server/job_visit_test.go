package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func verifyJobVisit(t *testing.T,
	do func(string, string, any, string, map[string]string, int) *httptest.ResponseRecorder,
	handler http.Handler, manager, worker, otherWorker string,
) {
	t.Helper()
	const jobPath = "/api/v1/jobs/"
	var template checklistVersion
	decodeSchedulingResponse(t, do("POST", "/api/v1/checklist-templates", map[string]any{
		"title": "Visit verification", "serviceType": "visit_check",
		"steps": []checklistStep{{Title: "Photograph the kitchen", RequiredEvidence: []string{"photo"}}},
	}, manager, nil, 201), &template)
	schedule := func(propertyID, workerName string) string {
		t.Helper()
		var workers []struct{ ID, Name string }
		decodeSchedulingResponse(t, do("GET", "/api/v1/properties/"+propertyID+"/workers", nil, manager, nil, 200), &workers)
		for _, candidate := range workers {
			if candidate.Name == workerName {
				response := do("POST", "/api/v1/jobs", map[string]any{
					"title": "Visit verification", "propertyId": propertyID,
					"workerId": candidate.ID, "checklistVersionId": template.ID,
					"accessStart": "2026-12-21T09:00:00-04:00", "accessEnd": "2026-12-21T15:00:00-04:00",
					"scheduledAt": "2026-12-21T09:30:00-04:00",
				}, manager, nil, 201)
				return jobPath + getScheduledJob(t, response).ID
			}
		}
		t.Fatalf("%s was absent from workers for property %s", workerName, propertyID)
		return ""
	}
	casa := schedule(casaID, "Mateo Cruz")
	villa := schedule(villaID, "Lucía Vega")

	readWork := func(response *httptest.ResponseRecorder) jobWork {
		t.Helper()
		var work jobWork
		decodeSchedulingResponse(t, response, &work)
		return work
	}
	at := func(hour, minute, millisecond int) time.Time {
		return time.Date(2026, time.December, 21, hour, minute, 0, millisecond*int(time.Millisecond), time.FixedZone("AST", -4*60*60))
	}
	casaArrival := visitAction{"12570000-0000-4000-8000-000000000001", "arrival", at(9, 0, 0)}
	casaDeparture := visitAction{"12570000-0000-4000-8000-000000000002", "departure", at(10, 15, 0)}
	villaArrival := visitAction{"12570000-0000-4000-8000-000000000003", "arrival", at(13, 0, 123)}
	villaDeparture := visitAction{"12570000-0000-4000-8000-000000000004", "departure", at(14, 10, 456)}

	initial := readWork(do("GET", casa+"/work", nil, worker, nil, 200))
	if initial.Visit.Arrival != nil || initial.Visit.Departure != nil {
		t.Fatalf("new job has visit events: %+v", initial.Visit)
	}
	do("POST", casa+"/visit", visitAction{ID: casaArrival.ID, Kind: "arrival"}, worker, nil, 400)
	do("POST", casa+"/visit", casaArrival, manager, nil, 403)
	do("POST", casa+"/visit", casaArrival, otherWorker, nil, 404)
	do("POST", villa+"/visit", villaArrival, worker, nil, 404)
	do("GET", casa+"/work", nil, otherWorker, nil, 404)
	do("GET", villa+"/work", nil, worker, nil, 404)
	do("POST", casa+"/visit", casaArrival, worker, nil, 200)
	do("POST", casa+"/visit", casaDeparture, worker, nil, 200)

	// The sync retry sends identical bytes even when callers race.
	replay, err := json.Marshal(villaArrival)
	if err != nil {
		t.Fatal(err)
	}
	var retries sync.WaitGroup
	for range 3 {
		retries.Go(func() {
			req := httptest.NewRequest("POST", villa+"/visit", bytes.NewReader(replay))
			req.Header.Set("Authorization", "Bearer "+otherWorker)
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != 200 {
				t.Errorf("concurrent visit replay returned %d [%s]", response.Code, response.Body)
			}
		})
	}
	retries.Wait()
	do("POST", villa+"/visit", villaDeparture, otherWorker, nil, 200)
	do("POST", villa+"/visit", villaDeparture, otherWorker, nil, 200)
	do("POST", villa+"/visit", visitAction{villaArrival.ID, "arrival", at(14, 30, 0)}, otherWorker, nil, 409)
	do("POST", villa+"/visit", visitAction{"12570000-0000-4000-8000-000000000005", "arrival", at(14, 30, 0)}, otherWorker, nil, 409)

	for _, visit := range []struct {
		path               string
		arrival, departure visitAction
	}{{casa, casaArrival, casaDeparture}, {villa, villaArrival, villaDeparture}} {
		work := readWork(do("GET", visit.path+"/work", nil, manager, nil, 200))
		if work.Visit.Arrival == nil || work.Visit.Departure == nil ||
			!work.Visit.Arrival.Equal(visit.arrival.At) || !work.Visit.Departure.Equal(visit.departure.At) {
			t.Fatalf("visit timestamps differ from device time: %+v", work.Visit)
		}
		if work.State != workInProgress || work.CompletedSteps != 0 || work.CompletedAt != nil {
			t.Fatalf("departure changed checklist completion: %+v", work)
		}
	}
}
