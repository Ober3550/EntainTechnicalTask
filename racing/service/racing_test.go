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
}

var fixtureRaces = []fixtureRace{
	{id: 1, meetingID: 1, visible: true},
	{id: 2, meetingID: 1, visible: false},
	{id: 3, meetingID: 2, visible: true},
	{id: 4, meetingID: 2, visible: false},
	{id: 5, meetingID: 3, visible: true},
	{id: 6, meetingID: 4, visible: false},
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

	start := time.Date(2021, 1, 1, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	for _, r := range fixtureRaces {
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
