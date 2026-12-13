package service

import (
	"database/sql"
	"fmt"
	"sort"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/net/context"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"git.neds.sh/matty/entain/racing/db"
	"git.neds.sh/matty/entain/racing/proto/racing"
)

// fixtureRace is a known race row inserted into the test database.
type fixtureRace struct {
	id        int64
	meetingID int64
	visible   bool
	// startOffset is minutes after baseStart; deliberately not in id order
	// so ordering tests can tell sorted output from insertion order.
	startOffset int
}

var baseStart = time.Now()

var fixtureRaces = []fixtureRace{
	{id: 1, meetingID: 1, visible: true, startOffset: 30},
	{id: 2, meetingID: 1, visible: false, startOffset: 50},
	{id: 3, meetingID: 2, visible: true, startOffset: 10},
	{id: 4, meetingID: 2, visible: false, startOffset: 60},
	{id: 5, meetingID: 3, visible: true, startOffset: 20},
	{id: 6, meetingID: 4, visible: false, startOffset: 40},
}

// newTestDB returns an in-memory SQLite database with an empty races table.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()

	sqlDB, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("opening in-memory db: %v", err)
	}
	// Each connection to :memory: is a separate database, so pin to one.
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })

	if _, err := sqlDB.Exec(`CREATE TABLE races (id INTEGER PRIMARY KEY, meeting_id INTEGER, name TEXT, number INTEGER, visible INTEGER, advertised_start_time DATETIME)`); err != nil {
		t.Fatalf("creating races table: %v", err)
	}

	return sqlDB
}

// insertRace adds a single race row, storing start as RFC3339 like the seeder.
func insertRace(t *testing.T, sqlDB *sql.DB, id, meetingID int64, visible bool, start time.Time) {
	t.Helper()

	if _, err := sqlDB.Exec(
		`INSERT INTO races(id, meeting_id, name, number, visible, advertised_start_time) VALUES (?,?,?,?,?,?)`,
		id, meetingID, fmt.Sprintf("Race %d", id), 1, visible, start.Format(time.RFC3339),
	); err != nil {
		t.Fatalf("inserting race %d: %v", id, err)
	}
}

// newTestService returns a racing service backed by an in-memory SQLite
// database populated with fixtureRaces, rather than random seed data.
func newTestService(t *testing.T) Racing {
	t.Helper()

	sqlDB := newTestDB(t)
	for _, r := range fixtureRaces {
		insertRace(t, sqlDB, r.id, r.meetingID, r.visible, baseStart.Add(time.Duration(r.startOffset)*time.Minute))
	}

	return NewRacingService(db.NewRacesRepo(sqlDB))
}

// fixtureStart returns the stored (second-truncated) start of a fixture race
// offset by extra minutes, formatted for use in a filter.
func fixtureStart(offsetMinutes int) string {
	return baseStart.Add(time.Duration(offsetMinutes) * time.Minute).UTC().Format(time.RFC3339)
}

func listRaces(t *testing.T, svc Racing, req *racing.ListRacesRequest) []*racing.Race {
	t.Helper()

	resp, err := svc.ListRaces(context.Background(), req)
	if err != nil {
		t.Fatalf("ListRaces(filter=%q, order_by=%q) returned error: %v", req.GetFilter(), req.GetOrderBy(), err)
	}

	return resp.GetRaces()
}

func raceIDs(races []*racing.Race) []int64 {
	ids := make([]int64, 0, len(races))
	for _, race := range races {
		ids = append(ids, race.Id)
	}
	return ids
}

func sortedRaceIDs(races []*racing.Race) []int64 {
	ids := raceIDs(races)
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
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

func TestListRaces_Filters(t *testing.T) {
	tests := []struct {
		name    string
		filter  string
		wantIDs []int64
	}{
		{name: "empty filter returns all races", filter: "", wantIDs: []int64{1, 2, 3, 4, 5, 6}},
		{name: "single meeting id", filter: "meeting_id = 1", wantIDs: []int64{1, 2}},
		{name: "multiple meeting ids", filter: "meeting_id = 2 OR meeting_id = 3", wantIDs: []int64{3, 4, 5}},
		{name: "unknown meeting id returns nothing", filter: "meeting_id = 99", wantIDs: nil},
		{name: "meeting id not equal", filter: "meeting_id != 1", wantIDs: []int64{3, 4, 5, 6}},
		{name: "meeting id range", filter: "meeting_id >= 2 AND meeting_id < 4", wantIDs: []int64{3, 4, 5}},
		{name: "visible true returns only visible races", filter: "visible = true", wantIDs: []int64{1, 3, 5}},
		{name: "visible false returns only hidden races", filter: "visible = false", wantIDs: []int64{2, 4, 6}},
		{name: "NOT negates a comparison", filter: "NOT visible = true", wantIDs: []int64{2, 4, 6}},
		{name: "minus negates a comparison", filter: "-visible = true", wantIDs: []int64{2, 4, 6}},
		{name: "by id", filter: "id = 3", wantIDs: []int64{3}},
		{name: "by name", filter: `name = "Race 5"`, wantIDs: []int64{5}},
		{
			name:    "meeting ids combined with visible true",
			filter:  "(meeting_id = 1 OR meeting_id = 2) AND visible = true",
			wantIDs: []int64{1, 3},
		},
		{
			// AIP-160 binds OR tighter than AND, so this is
			// (meeting_id = 2 OR meeting_id = 3) AND visible = false.
			// With SQL precedence it would wrongly also return 3.
			name:    "OR binds tighter than AND",
			filter:  "meeting_id = 2 OR meeting_id = 3 AND visible = false",
			wantIDs: []int64{4},
		},
		{
			name:    "start time after a timestamp string",
			filter:  fmt.Sprintf("advertised_start_time > %q", fixtureStart(25)),
			wantIDs: []int64{1, 2, 4, 6},
		},
		{
			name:    "start time before a timestamp() literal",
			filter:  fmt.Sprintf("advertised_start_time < timestamp(%q)", fixtureStart(25)),
			wantIDs: []int64{3, 5},
		},
		{
			// The same instant written with a +10:00 offset must compare as a
			// point in time, not as text.
			name:    "start time compared across time zones",
			filter:  fmt.Sprintf("advertised_start_time > %q", baseStart.Add(25*time.Minute).In(time.FixedZone("AEST", 10*60*60)).Format(time.RFC3339)),
			wantIDs: []int64{1, 2, 4, 6},
		},
		{
			name:    "start time window combined with visibility",
			filter:  fmt.Sprintf("advertised_start_time >= %q AND advertised_start_time <= %q AND visible = false", fixtureStart(35), fixtureStart(55)),
			wantIDs: []int64{2, 6},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			races := listRaces(t, newTestService(t), &racing.ListRacesRequest{Filter: tc.filter})

			if got := sortedRaceIDs(races); !equalIDs(got, tc.wantIDs) {
				t.Errorf("filter %q: got race ids %v, want %v", tc.filter, got, tc.wantIDs)
			}
		})
	}
}

func TestListRaces_OrderBy(t *testing.T) {
	tests := []struct {
		name    string
		filter  string
		orderBy string
		// wantIDs is the exact expected order.
		wantIDs []int64
	}{
		{name: "ascending by default", orderBy: "advertised_start_time", wantIDs: []int64{3, 5, 1, 6, 2, 4}},
		{name: "explicit ascending", orderBy: "advertised_start_time asc", wantIDs: []int64{3, 5, 1, 6, 2, 4}},
		{name: "descending", orderBy: "advertised_start_time desc", wantIDs: []int64{4, 2, 6, 1, 5, 3}},
		{name: "by id descending", orderBy: "id desc", wantIDs: []int64{6, 5, 4, 3, 2, 1}},
		{
			name:    "multiple fields",
			orderBy: "meeting_id desc, advertised_start_time",
			wantIDs: []int64{6, 5, 3, 4, 1, 2},
		},
		{
			name:    "ascending combined with meeting id filter",
			filter:  "meeting_id = 1 OR meeting_id = 2",
			orderBy: "advertised_start_time",
			wantIDs: []int64{3, 1, 2, 4},
		},
		{
			name:    "descending combined with visible filter",
			filter:  "visible = true",
			orderBy: "advertised_start_time desc",
			wantIDs: []int64{1, 5, 3},
		},
		{
			name:    "descending combined with meeting ids and visible filters",
			filter:  "(meeting_id = 1 OR meeting_id = 2 OR meeting_id = 4) AND visible = false",
			orderBy: "advertised_start_time desc",
			wantIDs: []int64{4, 2, 6},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			races := listRaces(t, newTestService(t), &racing.ListRacesRequest{Filter: tc.filter, OrderBy: tc.orderBy})

			if got := raceIDs(races); !equalIDs(got, tc.wantIDs) {
				t.Errorf("order_by %q: got race ids in order %v, want %v", tc.orderBy, got, tc.wantIDs)
			}
		})
	}
}

// Without an order_by the result order is unspecified, so this only checks
// the request succeeds and returns the full set.
func TestListRaces_EmptyOrderBy(t *testing.T) {
	races := listRaces(t, newTestService(t), &racing.ListRacesRequest{OrderBy: ""})

	if got, want := sortedRaceIDs(races), []int64{1, 2, 3, 4, 5, 6}; !equalIDs(got, want) {
		t.Errorf("got race ids %v, want %v", got, want)
	}
}

func TestListRaces_InvalidArgument(t *testing.T) {
	tests := []struct {
		name    string
		filter  string
		orderBy string
	}{
		// Filters rejected by the type-checker built from the Race proto.
		{name: "filter on unknown field", filter: "track = 1"},
		{name: "filter status with a non-string", filter: "status = 1"},
		{name: "filter bool field with a string", filter: `visible = "yes"`},
		{name: "filter int field with a string", filter: `meeting_id = "one"`},
		{name: "filter syntax error", filter: "meeting_id ="},
		{name: "filter unbalanced parentheses", filter: "(visible = true"},
		// Filters that parse but this service doesn't support.
		{name: "filter timestamp that is not RFC 3339", filter: `advertised_start_time > "yesterday"`},
		{name: "filter with field on the right-hand side", filter: "1 = meeting_id"},
		{name: "filter with the has operator", filter: "name:Race"},
		{name: "filter with a bare term", filter: "Race"},
		{name: "filter with terms not joined by AND or OR", filter: "visible = true meeting_id = 1"},
		{name: "filter with a wildcard", filter: `name = "Race*"`},
		// Order by values rejected by reflection against the Race proto.
		{name: "order by unknown field", orderBy: "track"},
		{name: "order by nested path", orderBy: "advertised_start_time.seconds"},
		{name: "order by unrecognised direction", orderBy: "advertised_start_time sideways"},
		{name: "order by upper case direction", orderBy: "advertised_start_time DESC"},
		{name: "order by invalid character", orderBy: "advertised_start_time; DROP TABLE races"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newTestService(t).ListRaces(context.Background(), &racing.ListRacesRequest{Filter: tc.filter, OrderBy: tc.orderBy})
			if got := status.Code(err); got != codes.InvalidArgument {
				t.Errorf("filter %q, order_by %q: code = %v, want InvalidArgument (err: %v)", tc.filter, tc.orderBy, got, err)
			}
		})
	}
}

// Status is derived from advertised_start_time against the real clock, so
// these fixtures are placed relative to time.Now() and stay clear of the exact
// boundary (stored times are truncated to whole seconds).
func TestListRaces_Status(t *testing.T) {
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

	t.Run("single race", func(t *testing.T) {
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				sqlDB := newTestDB(t)
				insertRace(t, sqlDB, 1, 1, true, tc.start)
				svc := NewRacingService(db.NewRacesRepo(sqlDB))

				resp, err := svc.ListRaces(context.Background(), &racing.ListRacesRequest{})
				if err != nil {
					t.Fatalf("ListRaces returned error: %v", err)
				}
				if len(resp.Races) != 1 {
					t.Fatalf("got %d races, want 1", len(resp.Races))
				}
				if got := resp.Races[0].Status; got != tc.wantStatus {
					t.Errorf("start %s: got status %q, want %q", tc.start.Format(time.RFC3339), got, tc.wantStatus)
				}
			})
		}
	})

	// All races in one response, sorted and filtered, so each status must be
	// worked out per race rather than leaking between rows.
	t.Run("mixed races in one response", func(t *testing.T) {
		sqlDB := newTestDB(t)
		want := make(map[int64]string, len(tests))
		for i, tc := range tests {
			id := int64(i + 1)
			insertRace(t, sqlDB, id, 1, true, tc.start)
			want[id] = tc.wantStatus
		}
		svc := NewRacingService(db.NewRacesRepo(sqlDB))

		resp, err := svc.ListRaces(context.Background(), &racing.ListRacesRequest{
			Filter:  "meeting_id = 1 AND visible = true",
			OrderBy: "advertised_start_time",
		})
		if err != nil {
			t.Fatalf("ListRaces returned error: %v", err)
		}
		if len(resp.Races) != len(want) {
			t.Fatalf("got %d races, want %d", len(resp.Races), len(want))
		}

		for _, race := range resp.Races {
			if race.Status != want[race.Id] {
				t.Errorf("race %d (start %s): got status %q, want %q",
					race.Id, race.AdvertisedStartTime.AsTime().Format(time.RFC3339), race.Status, want[race.Id])
			}
		}
	})
}

// Status is a SQL expression, so it can be filtered and ordered on like a
// stored column, and those results must agree with the status returned.
func TestListRaces_FilterAndOrderByStatus(t *testing.T) {
	now := time.Now()
	sqlDB := newTestDB(t)
	insertRace(t, sqlDB, 1, 1, true, now.Add(-time.Hour))  // CLOSED
	insertRace(t, sqlDB, 2, 1, true, now.Add(time.Hour))   // OPEN
	insertRace(t, sqlDB, 3, 2, false, now.Add(-time.Hour)) // CLOSED
	insertRace(t, sqlDB, 4, 2, true, now.Add(2*time.Hour)) // OPEN
	svc := NewRacingService(db.NewRacesRepo(sqlDB))

	tests := []struct {
		name    string
		filter  string
		orderBy string
		// wantIDs is the exact expected order.
		wantIDs []int64
	}{
		{name: "open races", filter: `status = "OPEN"`, orderBy: "id", wantIDs: []int64{2, 4}},
		{name: "closed races", filter: `status = "CLOSED"`, orderBy: "id", wantIDs: []int64{1, 3}},
		{name: "not open", filter: `status != "OPEN"`, orderBy: "id", wantIDs: []int64{1, 3}},
		{name: "unknown status matches nothing", filter: `status = "PENDING"`, wantIDs: nil},
		{name: "status combined with other fields", filter: `status = "OPEN" AND meeting_id = 2`, orderBy: "id", wantIDs: []int64{4}},
		{name: "order by status then id", orderBy: "status, id", wantIDs: []int64{1, 3, 2, 4}},
		{name: "order by status descending then id", orderBy: "status desc, id", wantIDs: []int64{2, 4, 1, 3}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			races := listRaces(t, svc, &racing.ListRacesRequest{Filter: tc.filter, OrderBy: tc.orderBy})

			if got := raceIDs(races); !equalIDs(got, tc.wantIDs) {
				t.Errorf("filter %q, order_by %q: got race ids %v, want %v", tc.filter, tc.orderBy, got, tc.wantIDs)
			}
		})
	}
}

func TestGetRace(t *testing.T) {
	svc := newTestService(t)

	for _, want := range fixtureRaces {
		t.Run(fmt.Sprintf("race %d", want.id), func(t *testing.T) {
			race, err := svc.GetRace(context.Background(), &racing.GetRaceRequest{Id: want.id})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			wantStart := baseStart.Add(time.Duration(want.startOffset) * time.Minute).Truncate(time.Second)
			if race.GetId() != want.id {
				t.Errorf("id = %d, want %d", race.GetId(), want.id)
			}
			if race.GetMeetingId() != want.meetingID {
				t.Errorf("meeting id = %d, want %d", race.GetMeetingId(), want.meetingID)
			}
			if race.GetVisible() != want.visible {
				t.Errorf("visible = %v, want %v", race.GetVisible(), want.visible)
			}
			if got := race.GetAdvertisedStartTime().AsTime(); !got.Equal(wantStart) {
				t.Errorf("advertised start = %s, want %s", got, wantStart)
			}
			// Fixtures start 10-60 minutes after baseStart (time.Now()).
			if race.GetStatus() != "OPEN" {
				t.Errorf("status = %q, want OPEN", race.GetStatus())
			}
		})
	}
}

func TestGetRaceErrors(t *testing.T) {
	svc := newTestService(t)

	tests := []struct {
		name    string
		req     *racing.GetRaceRequest
		want    codes.Code
		wantMsg string
	}{
		{"nil request", nil, codes.InvalidArgument, "id is required"},
		{"missing id", &racing.GetRaceRequest{}, codes.InvalidArgument, "id is required"},
		{"negative id", &racing.GetRaceRequest{Id: -1}, codes.InvalidArgument, "id must be a positive integer"},
		{"unknown id", &racing.GetRaceRequest{Id: 99999}, codes.NotFound, "race 99999 not found"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.GetRace(context.Background(), tt.req)
			st := status.Convert(err)
			if st.Code() != tt.want {
				t.Errorf("code = %v, want %v (err: %v)", st.Code(), tt.want, err)
			}
			if st.Message() != tt.wantMsg {
				t.Errorf("message = %q, want %q", st.Message(), tt.wantMsg)
			}
		})
	}
}
