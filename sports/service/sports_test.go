package service

import (
	"database/sql"
	"fmt"
	"sort"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/net/context"

	"git.neds.sh/matty/entain/sports/db"
	"git.neds.sh/matty/entain/sports/proto/sports"
)

// fixtureEvent is a known event row inserted into the test database.
type fixtureEvent struct {
	id          int64
	sport       string
	competition string
	visible     bool
	// startOffset is minutes after baseStart; deliberately not in id order
	// so ordering tests can tell sorted output from insertion order.
	startOffset int
}

var baseStart = time.Now()

var fixtureEvents = []fixtureEvent{
	{id: 1, sport: "Soccer", competition: "Premier League", visible: true, startOffset: 30},
	{id: 2, sport: "Soccer", competition: "A-League", visible: false, startOffset: 50},
	{id: 3, sport: "Tennis", competition: "Wimbledon", visible: true, startOffset: 10},
	{id: 4, sport: "Tennis", competition: "Australian Open", visible: false, startOffset: 60},
	{id: 5, sport: "AFL", competition: "AFL Premiership", visible: true, startOffset: 20},
	{id: 6, sport: "Cricket", competition: "Big Bash League", visible: false, startOffset: 40},
}

func (f fixtureEvent) name() string { return fmt.Sprintf("Home %d vs Away %d", f.id, f.id) }

func (f fixtureEvent) start() time.Time {
	return baseStart.Add(time.Duration(f.startOffset) * time.Minute)
}

// newTestDB returns an in-memory SQLite database with an empty events table.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()

	sqlDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("opening in-memory db: %v", err)
	}
	// Each connection to :memory: is a separate database, so pin to one.
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })

	if _, err := sqlDB.Exec(`CREATE TABLE events (id INTEGER PRIMARY KEY, name TEXT, sport TEXT, competition TEXT, visible INTEGER, advertised_start_time DATETIME)`); err != nil {
		t.Fatalf("creating events table: %v", err)
	}

	return sqlDB
}

// insertEvent adds a single event row, storing start as RFC3339 like the seeder.
func insertEvent(t *testing.T, sqlDB *sql.DB, e fixtureEvent, start time.Time) {
	t.Helper()

	if _, err := sqlDB.Exec(
		`INSERT INTO events(id, name, sport, competition, visible, advertised_start_time) VALUES (?,?,?,?,?,?)`,
		e.id, e.name(), e.sport, e.competition, e.visible, start.Format(time.RFC3339),
	); err != nil {
		t.Fatalf("inserting event %d: %v", e.id, err)
	}
}

// newTestService returns a sports service backed by an in-memory SQLite
// database populated with fixtureEvents, rather than random seed data.
func newTestService(t *testing.T) Sports {
	t.Helper()

	sqlDB := newTestDB(t)
	for _, e := range fixtureEvents {
		insertEvent(t, sqlDB, e, e.start())
	}

	return NewSportsService(db.NewEventsRepo(sqlDB))
}

func listEvents(t *testing.T, svc Sports, req *sports.ListEventsRequest) []*sports.Event {
	t.Helper()

	resp, err := svc.ListEvents(context.Background(), req)
	if err != nil {
		t.Fatalf("ListEvents returned error: %v", err)
	}

	return resp.GetEvents()
}

func boolPtr(b bool) *bool { return &b }

func strPtr(s string) *string { return &s }

func eventIDs(events []*sports.Event) []int64 {
	ids := make([]int64, 0, len(events))
	for _, e := range events {
		ids = append(ids, e.GetId())
	}
	return ids
}

func equalIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Every column should land in the right field of the returned event.
func TestListEvents_Fields(t *testing.T) {
	events := listEvents(t, newTestService(t), &sports.ListEventsRequest{})
	if len(events) != len(fixtureEvents) {
		t.Fatalf("got %d events, want %d", len(events), len(fixtureEvents))
	}

	byID := make(map[int64]*sports.Event, len(events))
	for _, e := range events {
		byID[e.GetId()] = e
	}

	for _, want := range fixtureEvents {
		t.Run(fmt.Sprintf("event %d", want.id), func(t *testing.T) {
			got, ok := byID[want.id]
			if !ok {
				t.Fatalf("event %d missing from response", want.id)
			}

			wantStart := want.start().Truncate(time.Second)
			if got.GetName() != want.name() {
				t.Errorf("name = %q, want %q", got.GetName(), want.name())
			}
			if got.GetSport() != want.sport {
				t.Errorf("sport = %q, want %q", got.GetSport(), want.sport)
			}
			if got.GetCompetition() != want.competition {
				t.Errorf("competition = %q, want %q", got.GetCompetition(), want.competition)
			}
			if got.GetVisible() != want.visible {
				t.Errorf("visible = %v, want %v", got.GetVisible(), want.visible)
			}
			if start := got.GetAdvertisedStartTime().AsTime(); !start.Equal(wantStart) {
				t.Errorf("advertised start = %s, want %s", start, wantStart)
			}
			// Fixtures start 10-60 minutes after baseStart (time.Now()).
			if got.GetStatus() != "OPEN" {
				t.Errorf("status = %q, want OPEN", got.GetStatus())
			}
		})
	}
}

func TestListEvents_Filters(t *testing.T) {
	tests := []struct {
		name    string
		filter  *sports.ListEventsRequestFilter
		wantIDs []int64
	}{
		{
			name:    "nil filter returns all events",
			filter:  nil,
			wantIDs: []int64{1, 2, 3, 4, 5, 6},
		},
		{
			name:    "empty filter returns all events",
			filter:  &sports.ListEventsRequestFilter{},
			wantIDs: []int64{1, 2, 3, 4, 5, 6},
		},
		{
			name:    "single sport",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Soccer"}},
			wantIDs: []int64{1, 2},
		},
		{
			name:    "multiple sports",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Tennis", "AFL"}},
			wantIDs: []int64{3, 4, 5},
		},
		{
			name:    "unknown sport returns nothing",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Curling"}},
			wantIDs: nil,
		},
		{
			name:    "visible true returns only visible events",
			filter:  &sports.ListEventsRequestFilter{Visible: boolPtr(true)},
			wantIDs: []int64{1, 3, 5},
		},
		{
			name:    "visible false returns only hidden events",
			filter:  &sports.ListEventsRequestFilter{Visible: boolPtr(false)},
			wantIDs: []int64{2, 4, 6},
		},
		{
			name:    "sports combined with visible true",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Soccer", "Tennis"}, Visible: boolPtr(true)},
			wantIDs: []int64{1, 3},
		},
		{
			name:    "sports combined with visible false",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Tennis", "AFL"}, Visible: boolPtr(false)},
			wantIDs: []int64{4},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := listEvents(t, newTestService(t), &sports.ListEventsRequest{Filter: tc.filter})

			got := eventIDs(events)
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if !equalIDs(got, tc.wantIDs) {
				t.Errorf("got event ids %v, want %v", got, tc.wantIDs)
			}
		})
	}
}

func TestListEvents_OrderBy(t *testing.T) {
	tests := []struct {
		name    string
		filter  *sports.ListEventsRequestFilter
		orderBy *sports.ListEventsRequestOrderBy
		// wantIDs is the exact expected order.
		wantIDs []int64
	}{
		{
			name:    "advertised start time ascending",
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
			wantIDs: []int64{3, 5, 1, 6, 2, 4},
		},
		{
			name:    "advertised start time descending",
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{4, 2, 6, 1, 5, 3},
		},
		// The sports repo lower-cases the direction, so any casing is accepted.
		{
			name:    "upper case descending",
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("DESC")},
			wantIDs: []int64{4, 2, 6, 1, 5, 3},
		},
		{
			name:    "mixed case ascending",
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("Asc")},
			wantIDs: []int64{3, 5, 1, 6, 2, 4},
		},
		{
			name:    "ascending combined with sports filter",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Soccer", "Tennis"}},
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
			wantIDs: []int64{3, 1, 2, 4},
		},
		{
			name:    "descending combined with visible filter",
			filter:  &sports.ListEventsRequestFilter{Visible: boolPtr(true)},
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{1, 5, 3},
		},
		{
			name:    "descending combined with sports and visible filters",
			filter:  &sports.ListEventsRequestFilter{Sports: []string{"Soccer", "Tennis", "Cricket"}, Visible: boolPtr(false)},
			orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{4, 2, 6},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := listEvents(t, newTestService(t), &sports.ListEventsRequest{Filter: tc.filter, OrderBy: tc.orderBy})

			if got := eventIDs(events); !equalIDs(got, tc.wantIDs) {
				t.Errorf("got event ids in order %v, want %v", got, tc.wantIDs)
			}
		})
	}
}

// Without a recognised order the result order is unspecified, so these cases
// only check that the request succeeds and returns the full, unfiltered set.
func TestListEvents_OrderByIgnored(t *testing.T) {
	tests := []struct {
		name    string
		orderBy *sports.ListEventsRequestOrderBy
	}{
		{name: "nil order by", orderBy: nil},
		{name: "empty order by", orderBy: &sports.ListEventsRequestOrderBy{}},
		{name: "empty string direction", orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("")}},
		{name: "unrecognised direction", orderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("sideways")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			events := listEvents(t, newTestService(t), &sports.ListEventsRequest{OrderBy: tc.orderBy})

			got := eventIDs(events)
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if want := []int64{1, 2, 3, 4, 5, 6}; !equalIDs(got, want) {
				t.Errorf("got event ids %v, want %v", got, want)
			}
		})
	}
}

// Status is derived from advertised_start_time against the real clock, so
// these fixtures are placed relative to time.Now() and stay clear of the exact
// boundary (stored times are truncated to whole seconds).
func TestListEvents_Status(t *testing.T) {
	now := time.Now()
	aest := time.FixedZone("AEST", 10*60*60)

	tests := []struct {
		name       string
		start      time.Time
		wantStatus string
	}{
		{name: "years in the past is closed", start: now.AddDate(-5, 0, 0), wantStatus: "CLOSED"},
		{name: "a day ago is closed", start: now.Add(-24 * time.Hour), wantStatus: "CLOSED"},
		{name: "a few seconds ago is closed", start: now.Add(-5 * time.Second), wantStatus: "CLOSED"},
		{name: "a minute from now is open", start: now.Add(time.Minute), wantStatus: "OPEN"},
		{name: "a day from now is open", start: now.Add(24 * time.Hour), wantStatus: "OPEN"},
		{name: "years in the future is open", start: now.AddDate(5, 0, 0), wantStatus: "OPEN"},
		// The same instants written with a +10:00 offset must compare as
		// absolute times, not by their wall-clock text.
		{name: "past time stored in another time zone is closed", start: now.Add(-time.Hour).In(aest), wantStatus: "CLOSED"},
		{name: "future time stored in another time zone is open", start: now.Add(time.Hour).In(aest), wantStatus: "OPEN"},
	}

	t.Run("single event", func(t *testing.T) {
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				sqlDB := newTestDB(t)
				insertEvent(t, sqlDB, fixtureEvents[0], tc.start)

				events := listEvents(t, NewSportsService(db.NewEventsRepo(sqlDB)), &sports.ListEventsRequest{})
				if len(events) != 1 {
					t.Fatalf("got %d events, want 1", len(events))
				}
				if got := events[0].GetStatus(); got != tc.wantStatus {
					t.Errorf("start %s: got status %q, want %q", tc.start.Format(time.RFC3339), got, tc.wantStatus)
				}
			})
		}
	})

	// All events in one response, sorted and filtered, so each status must be
	// worked out per event rather than leaking between rows.
	t.Run("mixed events in one response", func(t *testing.T) {
		sqlDB := newTestDB(t)
		want := make(map[int64]string, len(tests))
		for i, tc := range tests {
			e := fixtureEvents[0]
			e.id = int64(i + 1)
			insertEvent(t, sqlDB, e, tc.start)
			want[e.id] = tc.wantStatus
		}

		events := listEvents(t, NewSportsService(db.NewEventsRepo(sqlDB)), &sports.ListEventsRequest{
			Filter:  &sports.ListEventsRequestFilter{Sports: []string{fixtureEvents[0].sport}, Visible: boolPtr(true)},
			OrderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
		})
		if len(events) != len(want) {
			t.Fatalf("got %d events, want %d", len(events), len(want))
		}

		for _, e := range events {
			if e.GetStatus() != want[e.GetId()] {
				t.Errorf("event %d (start %s): got status %q, want %q",
					e.GetId(), e.GetAdvertisedStartTime().AsTime().Format(time.RFC3339), e.GetStatus(), want[e.GetId()])
			}
		}
	})
}
