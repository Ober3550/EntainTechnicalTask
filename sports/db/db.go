package db

import (
	"fmt"
	"math/rand"
	"time"

	"syreclabs.com/go/faker"
)

// competitionsBySport lists the competitions seeded for each sport.
var competitionsBySport = map[string][]string{
	"Soccer":       {"Premier League", "A-League", "La Liga"},
	"Basketball":   {"NBA", "NBL"},
	"Tennis":       {"Australian Open", "Wimbledon"},
	"Cricket":      {"Big Bash League", "Test Series"},
	"Rugby League": {"NRL", "State of Origin"},
	"AFL":          {"AFL Premiership"},
}

// sportNames is a stable list of the seeded sports, used for random selection.
var sportNames = []string{"Soccer", "Basketball", "Tennis", "Cricket", "Rugby League", "AFL"}

func (r *eventsRepo) seed() error {
	statement, err := r.db.Prepare(`CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY, name TEXT, sport TEXT, competition TEXT, visible INTEGER, advertised_start_time DATETIME)`)
	if err == nil {
		_, err = statement.Exec()
	}

	for i := 1; i <= 100; i++ {
		sport := sportNames[rand.Intn(len(sportNames))]
		competitions := competitionsBySport[sport]

		statement, err = r.db.Prepare(`INSERT OR IGNORE INTO events(id, name, sport, competition, visible, advertised_start_time) VALUES (?,?,?,?,?,?)`)
		if err == nil {
			_, err = statement.Exec(
				i,
				fmt.Sprintf("%s vs %s", faker.Team().Name(), faker.Team().Name()),
				sport,
				competitions[rand.Intn(len(competitions))],
				faker.Number().Between(0, 1),
				faker.Time().Between(time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 2)).Format(time.RFC3339),
			)
		}
	}

	return err
}
