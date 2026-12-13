package service

import (
	"database/sql"
	"sort"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/net/context"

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

var baseStart = time.Date(2021, 1, 1, 12, 0, 0, 0, time.UTC)

var fixtureRaces = []fixtureRace{
	{id: 1, meetingID: 1, visible: true, startOffset: 30},
	{id: 2, meetingID: 1, visible: false, startOffset: 50},
	{id: 3, meetingID: 2, visible: true, startOffset: 10},
	{id: 4, meetingID: 2, visible: false, startOffset: 60},
	{id: 5, meetingID: 3, visible: true, startOffset: 20},
	{id: 6, meetingID: 4, visible: false, startOffset: 40},
}

// newTestService returns a racing service backed by an in-memory SQLite
// database populated with fixtureRaces, rather than random seed data.
func newTestService(t *testing.T) Racing {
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

	for _, r := range fixtureRaces {
		start := baseStart.Add(time.Duration(r.startOffset) * time.Minute).Format(time.RFC3339)
		if _, err := sqlDB.Exec(
			`INSERT INTO races(id, meeting_id, name, number, visible, advertised_start_time) VALUES (?,?,?,?,?,?)`,
			r.id, r.meetingID, "Race", 1, r.visible, start,
		); err != nil {
			t.Fatalf("inserting race %d: %v", r.id, err)
		}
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
