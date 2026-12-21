package store

import (
	"context"
	"database/sql"
	"errors"
)

// Agent is an operator agent (e.g. Hermes) the owner added. Its container is
// derived from ID; it is not stored.
type AgentInstance struct {
	ID, OwnerToken, Package, Name string
	ConnectionID, Model           string
	SecretHash                    string
	APIKeyCiphertext, APIKeyNonce []byte
	TelegramCiphertext            []byte
	TelegramNonce                 []byte
	TelegramAllowedUsers          string
	AppsDay                       string // UTC date the counter below belongs to
	AppsToday                     int    // apps this agent created that day
	CreatedAt                     string
}

const agentInstanceColumns = `id, owner_token, package, name, connection_id, model, secret_hash,
	api_key_ciphertext, api_key_nonce, telegram_ciphertext, telegram_nonce, telegram_allowed_users, apps_day, apps_today, created_at`

func scanAgentInstance(row scanner) (*AgentInstance, error) {
	h := &AgentInstance{}
	err := row.Scan(&h.ID, &h.OwnerToken, &h.Package, &h.Name, &h.ConnectionID, &h.Model, &h.SecretHash,
		&h.APIKeyCiphertext, &h.APIKeyNonce, &h.TelegramCiphertext, &h.TelegramNonce, &h.TelegramAllowedUsers, &h.AppsDay, &h.AppsToday, &h.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return h, err
}

func (s *Store) CreateAgentInstance(ctx context.Context, h *AgentInstance) error {
	return s.submit(ctx, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `INSERT INTO agent_instance (`+agentInstanceColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			h.ID, h.OwnerToken, h.Package, h.Name, h.ConnectionID, h.Model, h.SecretHash,
			h.APIKeyCiphertext, h.APIKeyNonce, h.TelegramCiphertext, h.TelegramNonce, h.TelegramAllowedUsers, h.AppsDay, h.AppsToday, h.CreatedAt)
		return err
	})
}

// GetAgentInstanceForOwner returns the owner's agent, or ErrNotFound.
func (s *Store) GetAgentInstanceForOwner(ctx context.Context, id, owner string) (*AgentInstance, error) {
	return scanAgentInstance(s.db.QueryRowContext(ctx,
		`SELECT `+agentInstanceColumns+` FROM agent_instance WHERE id = ? AND owner_token = ?`, id, owner))
}

// GetAgentInstanceBySecretHash authenticates an agent by its secret's hash.
func (s *Store) GetAgentInstanceBySecretHash(ctx context.Context, hash string) (*AgentInstance, error) {
	return scanAgentInstance(s.db.QueryRowContext(ctx,
		`SELECT `+agentInstanceColumns+` FROM agent_instance WHERE secret_hash = ?`, hash))
}

func (s *Store) ListAgentInstancesForOwner(ctx context.Context, owner string) ([]*AgentInstance, error) {
	return s.listAgentInstances(ctx, `WHERE owner_token = ?`, owner)
}

// ListAgentInstances is every agent, for engine-wide upkeep.
func (s *Store) ListAgentInstances(ctx context.Context) ([]*AgentInstance, error) {
	return s.listAgentInstances(ctx, ``)
}

func (s *Store) listAgentInstances(ctx context.Context, where string, args ...any) ([]*AgentInstance, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+agentInstanceColumns+` FROM agent_instance `+where+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*AgentInstance{}
	for rows.Next() {
		h, err := scanAgentInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// RotateAgentInstanceSecret replaces the agent secret's hash (on every container
// re-creation, so a leaked secret dies with its container).
func (s *Store) RotateAgentInstanceSecret(ctx context.Context, id, hash string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `UPDATE agent_instance SET secret_hash = ? WHERE id = ?`, hash, id)
		return err
	})
}

// SetAgentInstanceModel changes the model connection an agent thinks with.
func (s *Store) SetAgentInstanceModel(ctx context.Context, id, connectionID, model string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `UPDATE agent_instance SET connection_id = ?, model = ? WHERE id = ?`, connectionID, model, id)
		return err
	})
}

// SetAgentInstanceName renames an agent (what the person sees).
func (s *Store) SetAgentInstanceName(ctx context.Context, id, name string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx, `UPDATE agent_instance SET name = ? WHERE id = ?`, name, id)
		return err
	})
}

func (s *Store) DeleteAgentInstance(ctx context.Context, id string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		if _, err := db.ExecContext(ctx,
			`DELETE FROM vault_grants WHERE principal_kind = 'agent' AND principal_id = ?`, id); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, `DELETE FROM agent_instance WHERE id = ?`, id)
		return err
	})
}

// TakeAgentAppSlot counts one app created today against the agent's daily
// limit; false when the limit is reached. day is the UTC date (YYYY-MM-DD).
func (s *Store) TakeAgentAppSlot(ctx context.Context, id, day string, limit int) (bool, error) {
	took := false
	err := s.submit(ctx, func(db *sql.DB) error {
		res, err := db.ExecContext(ctx, `UPDATE agent_instance SET
			apps_today = CASE WHEN apps_day = ? THEN apps_today + 1 ELSE 1 END, apps_day = ?
			WHERE id = ? AND (apps_day <> ? OR apps_today < ?)`, day, day, id, day, limit)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		took = n == 1
		return nil
	})
	return took, err
}
