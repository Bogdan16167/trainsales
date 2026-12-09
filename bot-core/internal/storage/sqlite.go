package storage

import (
	"Trainsales/internal/worker"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

type SQLiteStorage struct {
	db *sql.DB
}

func NewSQLite(path string) (*SQLiteStorage, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite позволяет только одну запись одновременно — лимит в 1 соединение
	// защищает от ошибок "database is locked" при работе нескольких горутин.
	db.SetMaxOpenConns(1)

	query := `
	CREATE TABLE IF NOT EXISTS requests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		chat_id INTEGER NOT NULL,
		from_city TEXT NOT NULL,
		to_city TEXT NOT NULL,
		travel_date TEXT NOT NULL,
		number_of_people INTEGER NOT NULL,
		class TEXT NOT NULL DEFAULT '',
		max_price REAL NOT NULL DEFAULT 0
	);`

	if _, err := db.Exec(query); err != nil {
		db.Close()
		return nil, fmt.Errorf("create table: %w", err)
	}

	return &SQLiteStorage{db: db}, nil
}

func (s *SQLiteStorage) Close() error {
	return s.db.Close()
}

func (s *SQLiteStorage) Add(req worker.Request) (int, error) {
	res, err := s.db.Exec(
		`INSERT INTO requests (chat_id, from_city, to_city, travel_date, number_of_people, class, max_price)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		req.ChatID, req.From, req.To, req.Date, req.NumberOfPeople, req.Class, req.MaxPrice,
	)
	if err != nil {
		return 0, err
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	return int(id), nil
}

func (s *SQLiteStorage) Delete(id int) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM requests WHERE id = ?`, id)
	if err != nil {
		return false, err
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (s *SQLiteStorage) GetAll() ([]worker.Request, error) {
	rows, err := s.db.Query(
		`SELECT id, chat_id, from_city, to_city, travel_date, number_of_people, class, max_price
		 FROM requests`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRequests(rows)
}

func (s *SQLiteStorage) GetByChatID(chatID int64) ([]worker.Request, error) {
	rows, err := s.db.Query(
		`SELECT id, chat_id, from_city, to_city, travel_date, number_of_people, class, max_price
		 FROM requests WHERE chat_id = ?`,
		chatID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRequests(rows)
}

func scanRequests(rows *sql.Rows) ([]worker.Request, error) {
	var result []worker.Request
	for rows.Next() {
		var r worker.Request
		if err := rows.Scan(
			&r.ID, &r.ChatID, &r.From, &r.To, &r.Date,
			&r.NumberOfPeople, &r.Class, &r.MaxPrice,
		); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}
