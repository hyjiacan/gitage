package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"gitage/internal/model"
)

// FileMetaRecord is a derived metadata index row.
type FileMetaRecord struct {
	Path       string
	CommitHash string
	Author     string
	Date       string
	Message    string
}

// IndexState tracks incremental indexing progress for one content branch.
type IndexState struct {
	Owner             string
	Repo              string
	BranchKey         string
	LastIndexedCommit string
	IndexedAt         string
	Status            string
}

// UpsertFileMeta replaces per-path metadata for one branch in a transaction.
func (s *Store) UpsertFileMeta(owner, repo, branchKey string, records []FileMetaRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO file_meta_index (owner, repo, branch_key, path, commit_hash, author, date, message) VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(owner, repo, branch_key, path) DO UPDATE SET commit_hash=excluded.commit_hash, author=excluded.author, date=excluded.date, message=excluded.message`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, r := range records {
		if _, err := stmt.Exec(owner, repo, branchKey, r.Path, r.CommitHash, r.Author, r.Date, r.Message); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// DeleteFileMetaPaths removes indexed rows for deleted/renamed paths of a branch.
func (s *Store) DeleteFileMetaPaths(owner, repo, branchKey string, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`DELETE FROM file_meta_index WHERE owner=? AND repo=? AND branch_key=? AND path=?`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, p := range paths {
		if _, err := stmt.Exec(owner, repo, branchKey, p); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// GetFileMetaMap returns indexed metadata for requested paths.
func (s *Store) GetFileMetaMap(owner, repo, branchKey string, paths []string) (map[string]model.FileMeta, error) {
	result := make(map[string]model.FileMeta, len(paths))
	if len(paths) == 0 {
		return result, nil
	}
	// Query in chunks to stay well below SQLite variable limits.
	for start := 0; start < len(paths); start += 200 {
		end := start + 200
		if end > len(paths) {
			end = len(paths)
		}
		chunk := paths[start:end]
		placeholders := make([]string, len(chunk))
		args := []any{owner, repo, branchKey}
		for i, p := range chunk {
			placeholders[i] = "?"
			args = append(args, p)
		}
		q := `SELECT path, author, date, message FROM file_meta_index WHERE owner=? AND repo=? AND branch_key=? AND path IN (` + strings.Join(placeholders, ",") + `)`
		rows, err := s.DB.Query(q, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p, author, date, msg string
			if err := rows.Scan(&p, &author, &date, &msg); err != nil {
				rows.Close()
				return nil, err
			}
			result[p] = model.FileMeta{User: author, Date: date, Message: msg}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// ListRecentFileMeta returns the most recently modified indexed files for a branch.
func (s *Store) ListRecentFileMeta(owner, repo, branchKey string, limit int) ([]FileMetaRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 5000 {
		limit = 5000
	}
	rows, err := s.DB.Query(`SELECT path, commit_hash, author, date, message FROM file_meta_index WHERE owner=? AND repo=? AND branch_key=? ORDER BY date DESC LIMIT ?`, owner, repo, branchKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileMetaRecord
	for rows.Next() {
		var r FileMetaRecord
		if err := rows.Scan(&r.Path, &r.CommitHash, &r.Author, &r.Date, &r.Message); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountFileMeta returns indexed file count for a branch.
func (s *Store) CountFileMeta(owner, repo, branchKey string) (int, error) {
	var n int
	err := s.DB.QueryRow(`SELECT COUNT(*) FROM file_meta_index WHERE owner=? AND repo=? AND branch_key=?`, owner, repo, branchKey).Scan(&n)
	return n, err
}

// GetIndexState returns indexing progress state (nil if absent).
func (s *Store) GetIndexState(owner, repo, branchKey string) (*IndexState, error) {
	var st IndexState
	err := s.DB.QueryRow(`SELECT owner, repo, branch_key, last_indexed_commit, indexed_at, status FROM file_index_state WHERE owner=? AND repo=? AND branch_key=?`, owner, repo, branchKey).
		Scan(&st.Owner, &st.Repo, &st.BranchKey, &st.LastIndexedCommit, &st.IndexedAt, &st.Status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &st, nil
}

// SetIndexState upserts indexing progress.
func (s *Store) SetIndexState(st IndexState) error {
	if st.IndexedAt == "" {
		st.IndexedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err := s.DB.Exec(`INSERT INTO file_index_state (owner, repo, branch_key, last_indexed_commit, indexed_at, status) VALUES (?,?,?,?,?,?)
		ON CONFLICT(owner, repo, branch_key) DO UPDATE SET last_indexed_commit=excluded.last_indexed_commit, indexed_at=excluded.indexed_at, status=excluded.status`,
		st.Owner, st.Repo, st.BranchKey, st.LastIndexedCommit, st.IndexedAt, st.Status)
	return err
}

// ClearFileMeta deletes all derived metadata (used on cache rebuild).
func (s *Store) ClearFileMeta() error {
	if _, err := s.DB.Exec(`DELETE FROM file_meta_index`); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM file_index_state`)
	return err
}

// ClearFileMetaForBranch removes metadata and state for a branch.
func (s *Store) ClearFileMetaForBranch(owner, repo, branchKey string) error {
	if _, err := s.DB.Exec(`DELETE FROM file_meta_index WHERE owner=? AND repo=? AND branch_key=?`, owner, repo, branchKey); err != nil {
		return err
	}
	_, err := s.DB.Exec(`DELETE FROM file_index_state WHERE owner=? AND repo=? AND branch_key=?`, owner, repo, branchKey)
	return err
}
