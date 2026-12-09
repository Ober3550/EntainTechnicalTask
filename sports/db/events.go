package db

import (
	"database/sql"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"google.golang.org/protobuf/types/known/timestamppb"

	"git.neds.sh/matty/entain/sports/proto/sports"
)

const (
	statusOpen   = "OPEN"
	statusClosed = "CLOSED"
)

// EventsRepo provides repository access to sports events.
type EventsRepo interface {
	// Init will initialise our events repository.
	Init() error

	// List will return a list of events matching the filter, in the requested order.
	List(filter *sports.ListEventsRequestFilter, orderBy *sports.ListEventsRequestOrderBy) ([]*sports.Event, error)
}

type eventsRepo struct {
	db   *sql.DB
	init sync.Once
}

// NewEventsRepo creates a new events repository.
func NewEventsRepo(db *sql.DB) EventsRepo {
	return &eventsRepo{db: db}
}

// Init prepares the events repository dummy data.
func (r *eventsRepo) Init() error {
	var err error

	r.init.Do(func() {
		// For test/example purposes, we seed the DB with some dummy events.
		err = r.seed()
	})

	return err
}

func (r *eventsRepo) List(filter *sports.ListEventsRequestFilter, orderBy *sports.ListEventsRequestOrderBy) ([]*sports.Event, error) {
	query, args := applyFilterAndOrder(getEventQueries()[eventsList], filter, orderBy)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanEvents(rows)
}

// applyFilterAndOrder appends WHERE and ORDER BY clauses to the query. Values
// are always passed as bind args; only fixed column names are interpolated.
func applyFilterAndOrder(query string, filter *sports.ListEventsRequestFilter, orderBy *sports.ListEventsRequestOrderBy) (string, []interface{}) {
	var (
		clauses []string
		args    []interface{}
	)

	if len(filter.GetSports()) > 0 {
		clauses = append(clauses, "sport IN ("+strings.Repeat("?,", len(filter.GetSports())-1)+"?)")

		for _, sport := range filter.GetSports() {
			args = append(args, sport)
		}
	}

	if filter != nil && filter.Visible != nil {
		if filter.GetVisible() {
			clauses = append(clauses, "visible IS TRUE")
		} else {
			clauses = append(clauses, "visible IS FALSE")
		}
	}

	if len(clauses) != 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}

	if orderBy != nil && orderBy.AdvertisedStartTime != nil {
		switch strings.ToLower(orderBy.GetAdvertisedStartTime()) {
		case "desc":
			query += " ORDER BY advertised_start_time DESC"
		case "asc":
			query += " ORDER BY advertised_start_time ASC"
		}
	}

	return query, args
}

func scanEvents(rows *sql.Rows) ([]*sports.Event, error) {
	var events []*sports.Event

	for rows.Next() {
		var event sports.Event
		var advertisedStart time.Time

		if err := rows.Scan(&event.Id, &event.Name, &event.Sport, &event.Competition, &event.Visible, &advertisedStart); err != nil {
			return nil, err
		}

		event.AdvertisedStartTime = timestamppb.New(advertisedStart)
		event.Status = statusFor(advertisedStart, time.Now())

		events = append(events, &event)
	}

	return events, rows.Err()
}

// statusFor derives an event's status: OPEN until its advertised start, then CLOSED.
func statusFor(advertisedStart, now time.Time) string {
	if advertisedStart.After(now) {
		return statusOpen
	}

	return statusClosed
}
