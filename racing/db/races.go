package db

import (
	"database/sql"
	"errors"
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

	// List will return the races matching an AIP-160 filter, in the order given
	// by an AIP-132 order_by. Either may be empty. A malformed filter or
	// order_by returns an error wrapping ErrInvalidArgument.
	List(filter, orderBy string) ([]*racing.Race, error)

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

func (r *racesRepo) List(filter, orderBy string) ([]*racing.Race, error) {
	query := getRaceQueries()[racesList]

	where, args, err := raceSchema.where(filter)
	if err != nil {
		return nil, err
	}
	if where != "" {
		query += " WHERE " + where
	}

	order, err := raceSchema.orderBy(orderBy)
	if err != nil {
		return nil, err
	}
	if order != "" {
		query += " ORDER BY " + order
	}

	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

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
