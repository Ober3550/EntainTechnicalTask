package db

import (
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"google.golang.org/protobuf/types/known/timestamppb"

	"git.neds.sh/matty/entain/racing/proto/racing"
)

// RacesRepo provides repository access to races.
type RacesRepo interface {
	// Init will initialise our races repository.
	Init() error

	// List will return a list of races.
	List(filter *racing.ListRacesRequestFilter, order_by *racing.ListRacesRequestOrderBy) ([]*racing.Race, error)

	// Get will return the race with the given ID, or ErrNotFound.
	Get(id int64) (*racing.Race, error)
}

// ErrNotFound is returned when a requested race does not exist.
var ErrNotFound = errors.New("race not found")

type racesRepo struct {
	db   *sql.DB
	init sync.Once
}

// NewRacesRepo creates a new races repository.
func NewRacesRepo(db *sql.DB) RacesRepo {
	return &racesRepo{db: db}
}

// Init prepares the race repository dummy data.
func (r *racesRepo) Init() error {
	var err error

	r.init.Do(func() {
		// For test/example purposes, we seed the DB with some dummy races.
		err = r.seed()
	})

	return err
}

func (r *racesRepo) List(filter *racing.ListRacesRequestFilter, order_by *racing.ListRacesRequestOrderBy) ([]*racing.Race, error) {
	var (
		err   error
		query string
		args  []interface{}
	)

	query = getRaceQueries()[racesList]

	query, args = r.applyFilterAndOrder(query, filter, order_by)

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}

	return r.scanRaces(rows)
}

func (r *racesRepo) Get(id int64) (*racing.Race, error) {
	query := getRaceQueries()[racesList] + " WHERE id = ?"

	rows, err := r.db.Query(query, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	races, err := r.scanRaces(rows)
	if err != nil {
		return nil, err
	}

	if len(races) == 0 {
		return nil, ErrNotFound
	}

	return races[0], nil
}

func (r *racesRepo) applyFilterAndOrder(query string, filter *racing.ListRacesRequestFilter, order_by *racing.ListRacesRequestOrderBy) (string, []interface{}) {
	var (
		filterClauses []string
		orderClauses  []string
		args          []interface{}
	)

	if filter != nil {

		if len(filter.MeetingIds) > 0 {
			filterClauses = append(filterClauses, "meeting_id IN ("+strings.Repeat("?,", len(filter.MeetingIds)-1)+"?)")

			for _, meetingID := range filter.MeetingIds {
				args = append(args, meetingID)
			}
		}

		if filter.Visible != nil {
			if *filter.Visible == true {
				filterClauses = append(filterClauses, "visible IS TRUE")
			} else {
				filterClauses = append(filterClauses, "visible IS FALSE")
			}
		}

		if len(filterClauses) != 0 {
			query += " WHERE " + strings.Join(filterClauses, " AND ")
		}

	}

	if order_by != nil {
		if order_by.AdvertisedStartTime != nil {
			switch *order_by.AdvertisedStartTime {
			case "desc":
				orderClauses = append(orderClauses, "advertised_start_time DESC")
			case "asc":
				orderClauses = append(orderClauses, "advertised_start_time ASC")
			}
		}

		if len(orderClauses) != 0 {
			query += " ORDER BY " + strings.Join(orderClauses, ", ")
		}
	}

	return query, args
}

func (m *racesRepo) scanRaces(
	rows *sql.Rows,
) ([]*racing.Race, error) {
	var races []*racing.Race

	for rows.Next() {
		var race racing.Race
		var advertisedStart time.Time

		if err := rows.Scan(&race.Id, &race.MeetingId, &race.Name, &race.Number, &race.Visible, &advertisedStart); err != nil {
			if err == sql.ErrNoRows {
				return nil, nil
			}

			return nil, err
		}

		// CheckValid keeps the range validation ptypes.TimestampProto used to do.
		ts := timestamppb.New(advertisedStart)
		if err := ts.CheckValid(); err != nil {
			return nil, err
		}

		race.AdvertisedStartTime = ts

		if advertisedStart.After(time.Now()) {
			race.Status = "OPEN"
		} else {
			race.Status = "CLOSED"
		}

		races = append(races, &race)
	}

	return races, nil
}
