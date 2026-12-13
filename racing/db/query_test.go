package db

import (
	"errors"
	"reflect"
	"testing"

	"git.neds.sh/matty/entain/racing/proto/racing"
)

// The column mapping is checked against the Race proto by reflection, so a
// typo or a removed proto field fails at startup rather than at query time.
func TestNewQuerySchema_RejectsFieldsMissingFromProto(t *testing.T) {
	_, err := newQuerySchema(&racing.Race{}, map[string]string{"id": "id", "track": "track"})
	if err == nil {
		t.Fatal("expected an error for a column mapped to a field Race does not have")
	}
}

func TestNewQuerySchema_DetectsTimestampFieldsFromProto(t *testing.T) {
	if !raceSchema.timestamps["advertised_start_time"] {
		t.Error("advertised_start_time should be detected as a google.protobuf.Timestamp field")
	}
	for field := range raceColumns {
		if field != "advertised_start_time" && raceSchema.timestamps[field] {
			t.Errorf("%s should not be detected as a timestamp field", field)
		}
	}
}

// Values from the filter must only ever reach SQLite as bind arguments.
func TestWhere_ValuesAreBoundNotInterpolated(t *testing.T) {
	cond, args, err := raceSchema.where(`name = "x'; DROP TABLE races; --" AND meeting_id = 7 AND visible = false`)
	if err != nil {
		t.Fatalf("where returned error: %v", err)
	}

	if want := "((name = ? AND meeting_id = ?) AND visible = ?)"; cond != want {
		t.Errorf("condition = %q, want %q", cond, want)
	}
	if want := []interface{}{"x'; DROP TABLE races; --", int64(7), false}; !reflect.DeepEqual(args, want) {
		t.Errorf("args = %#v, want %#v", args, want)
	}
}

func TestWhere_TimestampsCompareAsUTCInstants(t *testing.T) {
	cond, args, err := raceSchema.where(`advertised_start_time >= "2026-12-11T10:00:00+10:00"`)
	if err != nil {
		t.Fatalf("where returned error: %v", err)
	}

	if want := "datetime(advertised_start_time) >= ?"; cond != want {
		t.Errorf("condition = %q, want %q", cond, want)
	}
	if want := []interface{}{"2026-12-11 00:00:00"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args = %#v, want %#v", args, want)
	}
}

func TestWhere_StatusUsesDerivedExpression(t *testing.T) {
	cond, args, err := raceSchema.where(`status = "OPEN"`)
	if err != nil {
		t.Fatalf("where returned error: %v", err)
	}

	if want := raceStatusSQL + " = ?"; cond != want {
		t.Errorf("condition = %q, want %q", cond, want)
	}
	if want := []interface{}{"OPEN"}; !reflect.DeepEqual(args, want) {
		t.Errorf("args = %#v, want %#v", args, want)
	}
}

func TestOrderBy_SQL(t *testing.T) {
	got, err := raceSchema.orderBy("meeting_id desc, advertised_start_time")
	if err != nil {
		t.Fatalf("orderBy returned error: %v", err)
	}

	if want := "meeting_id DESC, datetime(advertised_start_time) ASC"; got != want {
		t.Errorf("order by = %q, want %q", got, want)
	}
}

func TestQuerySchema_ErrorsWrapErrInvalidArgument(t *testing.T) {
	if _, _, err := raceSchema.where("track = 1"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("filter error %v does not wrap ErrInvalidArgument", err)
	}
	if _, err := raceSchema.orderBy("track"); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("order_by error %v does not wrap ErrInvalidArgument", err)
	}
}
