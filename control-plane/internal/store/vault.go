package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// VaultItem is one Vault entry (migrations/0033): a password or API key the
// person keeps in sandboxd. ValueCiphertext+ValueNonce are the sealed value;
// encryption happens in the API layer, the store only persists bytes. The
// plaintext never reaches the store.
type VaultItem struct {
	ID              string
	OwnerToken      string
	Name            string
	Description     string
	Username        string
	URL             string
	ValueCiphertext []byte
	ValueNonce      []byte
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// VaultGrant lets one principal use an item: an app (its processes get the
// value) or an agent (it may read the value with vault_get).
type VaultGrant struct {
	PrincipalKind string // "app" | "agent"
	PrincipalID   string
}

const (
	VaultPrincipalApp   = "app"
	VaultPrincipalAgent = "agent"
)

const vaultItemCols = `id, owner_token, name, description, username, url,
	       value_ciphertext, value_nonce, created_at, updated_at`

func scanVaultItem(sc scanner) (*VaultItem, error) {
	v := &VaultItem{}
	var created, updated int64
	err := sc.Scan(&v.ID, &v.OwnerToken, &v.Name, &v.Description, &v.Username, &v.URL,
		&v.ValueCiphertext, &v.ValueNonce, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	v.CreatedAt = time.Unix(created, 0).UTC()
	v.UpdatedAt = time.Unix(updated, 0).UTC()
	return v, nil
}

// CreateVaultItem inserts an item. ErrConflict when (owner, name) exists.
func (s *Store) CreateVaultItem(ctx context.Context, v *VaultItem) error {
	return s.submit(ctx, func(db *sql.DB) error {
		now := time.Now().Unix()
		_, err := db.ExecContext(ctx, `
			INSERT INTO vault_items
			  (id, owner_token, name, description, username, url,
			   value_ciphertext, value_nonce, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?)`,
			v.ID, v.OwnerToken, v.Name, v.Description, v.Username, v.URL,
			v.ValueCiphertext, v.ValueNonce, now, now)
		if isUniqueViolation(err) {
			return ErrConflict
		}
		if err == nil {
			v.CreatedAt = time.Unix(now, 0).UTC()
			v.UpdatedAt = v.CreatedAt
		}
		return err
	})
}

// ListVaultItems returns an owner's items, ordered by name.
func (s *Store) ListVaultItems(ctx context.Context, owner string) ([]*VaultItem, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+vaultItemCols+` FROM vault_items WHERE owner_token = ? ORDER BY name`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectVaultItems(rows)
}

func collectVaultItems(rows *sql.Rows) ([]*VaultItem, error) {
	var out []*VaultItem
	for rows.Next() {
		v, err := scanVaultItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetVaultItem returns an owner's item by name, or ErrNotFound (also for
// another owner's item: no existence leak).
func (s *Store) GetVaultItem(ctx context.Context, owner, name string) (*VaultItem, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+vaultItemCols+` FROM vault_items WHERE owner_token = ? AND name = ?`, owner, name)
	return scanVaultItem(row)
}

// UpdateVaultItem replaces an item's description, username, url and sealed
// value (the caller supplies the fully resolved fields). ErrNotFound when the
// owner has no such item.
func (s *Store) UpdateVaultItem(ctx context.Context, owner, name string, v *VaultItem) error {
	return s.submit(ctx, func(db *sql.DB) error {
		res, err := db.ExecContext(ctx, `
			UPDATE vault_items
			   SET description = ?, username = ?, url = ?,
			       value_ciphertext = ?, value_nonce = ?, updated_at = ?
			 WHERE owner_token = ? AND name = ?`,
			v.Description, v.Username, v.URL, v.ValueCiphertext, v.ValueNonce,
			time.Now().Unix(), owner, name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteVaultItem removes an owner's item and its grants. ErrNotFound when
// the owner has no such item.
func (s *Store) DeleteVaultItem(ctx context.Context, owner, name string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM vault_grants WHERE item_id IN
			  (SELECT id FROM vault_items WHERE owner_token = ? AND name = ?)`, owner, name); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM vault_items WHERE owner_token = ? AND name = ?`, owner, name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return tx.Commit()
	})
}

// SetVaultGrants replaces an item's allow list.
func (s *Store) SetVaultGrants(ctx context.Context, itemID string, grants []VaultGrant) error {
	return s.submit(ctx, func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `DELETE FROM vault_grants WHERE item_id = ?`, itemID); err != nil {
			return err
		}
		now := time.Now().Unix()
		for _, g := range grants {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO vault_grants (item_id, principal_kind, principal_id, created_at)
				VALUES (?,?,?,?)`, itemID, g.PrincipalKind, g.PrincipalID, now); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
}

// VaultGrantsForOwner returns every grant of an owner's items, by item id.
func (s *Store) VaultGrantsForOwner(ctx context.Context, owner string) (map[string][]VaultGrant, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.item_id, g.principal_kind, g.principal_id
		  FROM vault_grants g JOIN vault_items i ON i.id = g.item_id
		 WHERE i.owner_token = ?
		 ORDER BY g.principal_kind, g.created_at, g.principal_id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]VaultGrant{}
	for rows.Next() {
		var id string
		var g VaultGrant
		if err := rows.Scan(&id, &g.PrincipalKind, &g.PrincipalID); err != nil {
			return nil, err
		}
		out[id] = append(out[id], g)
	}
	return out, rows.Err()
}

// HasVaultGrant reports whether a principal is on an item's allow list.
func (s *Store) HasVaultGrant(ctx context.Context, itemID, kind, principalID string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM vault_grants
		 WHERE item_id = ? AND principal_kind = ? AND principal_id = ?`, itemID, kind, principalID).Scan(&n)
	return n > 0, err
}

// VaultItemsForPrincipal returns the owner's items a principal may use,
// ordered by name (sealed values included: the caller decrypts).
func (s *Store) VaultItemsForPrincipal(ctx context.Context, owner, kind, principalID string) ([]*VaultItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+vaultItemCols+` FROM vault_items
		 WHERE owner_token = ? AND id IN
		       (SELECT item_id FROM vault_grants WHERE principal_kind = ? AND principal_id = ?)
		 ORDER BY name`, owner, kind, principalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectVaultItems(rows)
}

// DeleteVaultGrantsForPrincipal drops every grant of a principal (an app or
// agent that is being removed).
func (s *Store) DeleteVaultGrantsForPrincipal(ctx context.Context, kind, principalID string) error {
	return s.submit(ctx, func(db *sql.DB) error {
		_, err := db.ExecContext(ctx,
			`DELETE FROM vault_grants WHERE principal_kind = ? AND principal_id = ?`, kind, principalID)
		return err
	})
}
