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
		id, meetingID, "Race", 1, visible, start.Format(time.RFC3339),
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

func boolPtr(b bool) *bool { return &b }

func TestListRaces_Filters(t *testing.T) {
	tests := []struct {
		name    string
		filter  *racing.ListRacesRequestFilter
		wantIDs []int64
	}{
		{
			name:    "nil filter returns all races",
			filter:  nil,
			wantIDs: []int64{1, 2, 3, 4, 5, 6},
		},
		{
			name:    "empty filter returns all races",
			filter:  &racing.ListRacesRequestFilter{},
			wantIDs: []int64{1, 2, 3, 4, 5, 6},
		},
		{
			name:    "single meeting id",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{1}},
			wantIDs: []int64{1, 2},
		},
		{
			name:    "multiple meeting ids",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{2, 3}},
			wantIDs: []int64{3, 4, 5},
		},
		{
			name:    "unknown meeting id returns nothing",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{99}},
			wantIDs: nil,
		},
		{
			name:    "visible true returns only visible races",
			filter:  &racing.ListRacesRequestFilter{Visible: boolPtr(true)},
			wantIDs: []int64{1, 3, 5},
		},
		{
			name:    "visible false returns only hidden races",
			filter:  &racing.ListRacesRequestFilter{Visible: boolPtr(false)},
			wantIDs: []int64{2, 4, 6},
		},
		{
			name:    "meeting ids combined with visible true",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{1, 2}, Visible: boolPtr(true)},
			wantIDs: []int64{1, 3},
		},
		{
			name:    "meeting ids combined with visible false",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{2, 3}, Visible: boolPtr(false)},
			wantIDs: []int64{4},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)

			resp, err := svc.ListRaces(context.Background(), &racing.ListRacesRequest{Filter: tc.filter})
			if err != nil {
				t.Fatalf("ListRaces returned error: %v", err)
			}

			gotIDs := make([]int64, 0, len(resp.Races))
			for _, race := range resp.Races {
				gotIDs = append(gotIDs, race.Id)

				if tc.filter != nil && tc.filter.Visible != nil && race.Visible != *tc.filter.Visible {
					t.Errorf("race %d has visible=%v, want %v", race.Id, race.Visible, *tc.filter.Visible)
				}
			}
			sort.Slice(gotIDs, func(i, j int) bool { return gotIDs[i] < gotIDs[j] })

			if !equalIDs(gotIDs, tc.wantIDs) {
				t.Errorf("got race ids %v, want %v", gotIDs, tc.wantIDs)
			}
		})
	}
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

func strPtr(s string) *string { return &s }

func TestListRaces_OrderBy(t *testing.T) {
	tests := []struct {
		name    string
		filter  *racing.ListRacesRequestFilter
		orderBy *racing.ListRacesRequestOrderBy
		// wantIDs is the exact expected order.
		wantIDs []int64
	}{
		{
			name:    "advertised start time ascending",
			orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
			wantIDs: []int64{3, 5, 1, 6, 2, 4},
		},
		{
			name:    "advertised start time descending",
			orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{4, 2, 6, 1, 5, 3},
		},
		{
			name:    "ascending combined with meeting id filter",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{1, 2}},
			orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
			wantIDs: []int64{3, 1, 2, 4},
		},
		{
			name:    "descending combined with visible filter",
			filter:  &racing.ListRacesRequestFilter{Visible: boolPtr(true)},
			orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{1, 5, 3},
		},
		{
			name:    "descending combined with meeting ids and visible filters",
			filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{1, 2, 4}, Visible: boolPtr(false)},
			orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("desc")},
			wantIDs: []int64{4, 2, 6},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)

			resp, err := svc.ListRaces(context.Background(), &racing.ListRacesRequest{Filter: tc.filter, OrderBy: tc.orderBy})
			if err != nil {
				t.Fatalf("ListRaces returned error: %v", err)
			}

			if got := raceIDs(resp.Races); !equalIDs(got, tc.wantIDs) {
				t.Errorf("got race ids in order %v, want %v", got, tc.wantIDs)
			}
		})
	}
}

// Without a recognised order the result order is unspecified, so these cases
// only check that the request succeeds and returns the full, unfiltered set.
func TestListRaces_OrderByIgnored(t *testing.T) {
	tests := []struct {
		name    string
		orderBy *racing.ListRacesRequestOrderBy
	}{
		{name: "nil order by", orderBy: nil},
		{name: "empty order by", orderBy: &racing.ListRacesRequestOrderBy{}},
		{name: "empty string direction", orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("")}},
		{name: "unrecognised direction", orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("sideways")}},
		{name: "upper case direction is not recognised", orderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("DESC")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestService(t)

			resp, err := svc.ListRaces(context.Background(), &racing.ListRacesRequest{OrderBy: tc.orderBy})
			if err != nil {
				t.Fatalf("ListRaces returned error: %v", err)
			}

			got := raceIDs(resp.Races)
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if want := []int64{1, 2, 3, 4, 5, 6}; !equalIDs(got, want) {
				t.Errorf("got race ids %v, want %v", got, want)
			}
		})
	}
}

func raceIDs(races []*racing.Race) []int64 {
	ids := make([]int64, 0, len(races))
	for _, race := range races {
		ids = append(ids, race.Id)
	}
	return ids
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
			Filter:  &racing.ListRacesRequestFilter{MeetingIds: []int64{1}, Visible: boolPtr(true)},
			OrderBy: &racing.ListRacesRequestOrderBy{AdvertisedStartTime: strPtr("asc")},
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
