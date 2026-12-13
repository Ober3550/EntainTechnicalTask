package db

const (
	racesList = "list"
)

// raceStatusSQL derives a race's status from advertised_start_time against
// SQLite's clock: OPEN while the start is in the future, CLOSED once it has
// passed. datetime() normalises stored RFC 3339 offsets to UTC, matching
// datetime('now'). Because status is computed in SQL rather than in Go, the
// same expression is selected into the response and used by raceColumns, so
// filters and order_by on status agree with the value returned.
const raceStatusSQL = `CASE WHEN datetime(advertised_start_time) > datetime('now') THEN 'OPEN' ELSE 'CLOSED' END`

func getRaceQueries() map[string]string {
	return map[string]string{
		racesList: `
			SELECT 
				id, 
				meeting_id, 
				name, 
				number, 
				visible, 
				advertised_start_time,
				` + raceStatusSQL + ` AS status
			FROM races
		`,
	}
}
