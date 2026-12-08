package service

import (
	"database/sql"
	"testing"

	"git.neds.sh/matty/entain/racing/db"
	"git.neds.sh/matty/entain/racing/proto/racing"
	"golang.org/x/net/context"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func newTestService(t *testing.T) Racing {
	t.Helper()

	conn, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	// Each connection to :memory: is a separate database, so pin to one.
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })

	repo := db.NewRacesRepo(conn)
	if err := repo.Init(); err != nil {
		t.Fatal(err)
	}

	return NewRacingService(repo)
}

func TestGetRace(t *testing.T) {
	svc := newTestService(t)

	race, err := svc.GetRace(context.Background(), &racing.GetRaceRequest{Id: 42})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if race.GetId() != 42 {
		t.Errorf("id = %d, want 42", race.GetId())
	}
	if race.GetStatus() != "OPEN" && race.GetStatus() != "CLOSED" {
		t.Errorf("status = %q, want OPEN or CLOSED", race.GetStatus())
	}
}

func TestGetRaceErrors(t *testing.T) {
	svc := newTestService(t)

	tests := []struct {
		name string
		id   int64
		want codes.Code
	}{
		{"missing id", 0, codes.InvalidArgument},
		{"negative id", -1, codes.InvalidArgument},
		{"unknown id", 99999, codes.NotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.GetRace(context.Background(), &racing.GetRaceRequest{Id: tt.id})
			if got := status.Code(err); got != tt.want {
				t.Errorf("code = %v, want %v (err: %v)", got, tt.want, err)
			}
		})
	}
}
