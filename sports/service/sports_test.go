package service

import (
	"database/sql"
	"testing"
	"time"

	"git.neds.sh/matty/entain/sports/db"
	"git.neds.sh/matty/entain/sports/proto/sports"
	"golang.org/x/net/context"
)

func newTestService(t *testing.T) Sports {
	t.Helper()

	conn, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	// Each connection to :memory: is a separate database, so pin to one.
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })

	repo := db.NewEventsRepo(conn)
	if err := repo.Init(); err != nil {
		t.Fatal(err)
	}

	return NewSportsService(repo)
}

func listEvents(t *testing.T, svc Sports, req *sports.ListEventsRequest) []*sports.Event {
	t.Helper()

	resp, err := svc.ListEvents(context.Background(), req)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}

	return resp.GetEvents()
}

func TestListEventsAll(t *testing.T) {
	events := listEvents(t, newTestService(t), &sports.ListEventsRequest{})

	if len(events) != 100 {
		t.Fatalf("got %d events, want 100", len(events))
	}

	for _, e := range events {
		if e.GetId() == 0 || e.GetName() == "" || e.GetAdvertisedStartTime() == nil {
			t.Errorf("event missing required fields: %v", e)
		}

		wantStatus := "CLOSED"
		if e.GetAdvertisedStartTime().AsTime().After(time.Now()) {
			wantStatus = "OPEN"
		}
		if e.GetStatus() != wantStatus {
			t.Errorf("event %d status = %q, want %q", e.GetId(), e.GetStatus(), wantStatus)
		}
	}
}

func TestListEventsFilter(t *testing.T) {
	svc := newTestService(t)
	visible := true

	events := listEvents(t, svc, &sports.ListEventsRequest{
		Filter: &sports.ListEventsRequestFilter{Sports: []string{"Tennis", "AFL"}, Visible: &visible},
	})

	for _, e := range events {
		if e.GetSport() != "Tennis" && e.GetSport() != "AFL" {
			t.Errorf("event %d has sport %q, want Tennis or AFL", e.GetId(), e.GetSport())
		}
		if !e.GetVisible() {
			t.Errorf("event %d is not visible", e.GetId())
		}
	}
}

func TestListEventsOrderBy(t *testing.T) {
	svc := newTestService(t)

	for _, dir := range []string{"asc", "desc"} {
		t.Run(dir, func(t *testing.T) {
			d := dir
			events := listEvents(t, svc, &sports.ListEventsRequest{
				OrderBy: &sports.ListEventsRequestOrderBy{AdvertisedStartTime: &d},
			})

			for i := 1; i < len(events); i++ {
				prev := events[i-1].GetAdvertisedStartTime().AsTime()
				cur := events[i].GetAdvertisedStartTime().AsTime()

				if (dir == "asc" && cur.Before(prev)) || (dir == "desc" && cur.After(prev)) {
					t.Fatalf("events %d and %d out of %s order", events[i-1].GetId(), events[i].GetId(), dir)
				}
			}
		})
	}
}
