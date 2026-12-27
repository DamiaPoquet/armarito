package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/DamiaPoquet/armarito/internal/db"
	"github.com/DamiaPoquet/armarito/internal/domain"
	"github.com/DamiaPoquet/armarito/internal/domain/events"
)

// Default Argon2id password hashing settings (19 MiB memory, 2 passes, 1 thread).
const (
	argonMemory  uint32 = 19 * 1024 // 19 MiB
	argonTime    uint32 = 2
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
)

// Service manages users, Argon2id credentials, sessions, scoped API keys, and app settings.
type Service struct {
	store      *db.Store
	events     *events.Hub
	sessionTTL time.Duration
}

func NewService(store *db.Store, hub *events.Hub, sessionTTL time.Duration) *Service {
	if sessionTTL <= 0 {
		sessionTTL = 30 * 24 * time.Hour
	}
	return &Service{
		store:      store,
		events:     hub,
		sessionTTL: sessionTTL,
	}
}

// HashPassword hashes a password with Argon2id and a random salt.
func HashPassword(password string) (string, error) {
	if len(password) < 6 {
		return "", domain.InvalidInput("password must be at least 6 characters")
	}
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	hash := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads, b64Salt, b64Hash), nil
}

// VerifyPassword checks a plaintext password against a stored Argon2id hash.
func VerifyPassword(password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("unsupported password hash format")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errors.New("incompatible argon2 version")
	}
	var mem, iters uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iters, &threads); err != nil {
		return false, errors.New("malformed argon2 parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	expectedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}
	if len(expectedHash) == 0 || len(expectedHash) > 1024 {
		return false, errors.New("invalid password hash length")
	}
	keyLen := uint32(len(expectedHash)) // #nosec G115 -- length is bounded to 1..1024 above
	computed := argon2.IDKey([]byte(password), salt, iters, mem, threads, keyLen)
	return subtle.ConstantTimeCompare(computed, expectedHash) == 1, nil
}

func randomTokenHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

// CreateUserInput defines payload for user creation.
type CreateUserInput struct {
	Username    string          `json:"username"`
	DisplayName string          `json:"display_name"`
	Password    string          `json:"password"`
	Role        domain.UserRole `json:"role"`
}

// UpdateUserInput defines partial user update fields.
type UpdateUserInput struct {
	DisplayName *string          `json:"display_name"`
	Password    *string          `json:"password"`
	Role        *domain.UserRole `json:"role"`
}

func (s *Service) HasUsers(ctx context.Context) (bool, error) {
	var n int
	if err := s.store.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// EnsureBootstrapAdmin creates a default admin user if the database has zero users.
// Returns true if a new user was created.
func (s *Service) EnsureBootstrapAdmin(ctx context.Context, username, password string) (bool, error) {
	has, err := s.HasUsers(ctx)
	if err != nil || has {
		return false, err
	}
	_, err = s.CreateUser(ctx, CreateUserInput{
		Username:    username,
		DisplayName: "Admin",
		Password:    password,
		Role:        domain.RoleAdmin,
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (domain.User, error) {
	username := strings.TrimSpace(in.Username)
	if username == "" {
		return domain.User{}, domain.InvalidInput("username is required")
	}
	role := in.Role
	if role == "" {
		role = domain.RoleMember
	}
	if role != domain.RoleAdmin && role != domain.RoleMember && role != domain.RoleReadOnly {
		return domain.User{}, domain.InvalidInput("role must be admin, member, or readonly")
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return domain.User{}, err
	}
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = username
	}

	var id int64
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, display_name, password_hash, role) VALUES (?, ?, ?, ?)`,
			username, display, hash, string(role))
		if err != nil {
			return domain.MapSQLiteError(err, "create user")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.User{}, err
	}
	return s.GetUser(ctx, id)
}

func (s *Service) GetUser(ctx context.Context, id int64) (domain.User, error) {
	var u domain.User
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, username, display_name, role, created_at, updated_at FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.NotFound("user", id)
	}
	return u, err
}

func (s *Service) GetUserByUsername(ctx context.Context, username string) (domain.User, error) {
	var u domain.User
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, username, display_name, role, created_at, updated_at FROM users WHERE username = ?`,
		strings.TrimSpace(username),
	).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.NotFound("user", username)
	}
	return u, err
}

func (s *Service) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := s.store.Reader().QueryContext(ctx,
		`SELECT id, username, display_name, role, created_at, updated_at FROM users ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.User{}
	for rows.Next() {
		var u domain.User
		if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Service) UpdateUser(ctx context.Context, id int64, in UpdateUserInput) (domain.User, error) {
	cur, err := s.GetUser(ctx, id)
	if err != nil {
		return domain.User{}, err
	}
	display := cur.DisplayName
	if in.DisplayName != nil {
		display = strings.TrimSpace(*in.DisplayName)
	}
	role := cur.Role
	if in.Role != nil {
		r := *in.Role
		if r != domain.RoleAdmin && r != domain.RoleMember && r != domain.RoleReadOnly {
			return domain.User{}, domain.InvalidInput("invalid role")
		}
		role = r
	}
	var newHash *string
	if in.Password != nil && *in.Password != "" {
		h, err := HashPassword(*in.Password)
		if err != nil {
			return domain.User{}, err
		}
		newHash = &h
	}

	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		if newHash != nil {
			_, err = tx.ExecContext(ctx,
				`UPDATE users SET display_name = ?, role = ?, password_hash = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
				display, string(role), *newHash, id)
		} else {
			_, err = tx.ExecContext(ctx,
				`UPDATE users SET display_name = ?, role = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
				display, string(role), id)
		}
		return domain.MapSQLiteError(err, "update user")
	})
	if err != nil {
		return domain.User{}, err
	}
	return s.GetUser(ctx, id)
}

func (s *Service) DeleteUser(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		if err != nil {
			return domain.MapSQLiteError(err, "delete user")
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("user", id)
		}
		return nil
	})
}

func (s *Service) Authenticate(ctx context.Context, username, password string) (domain.User, error) {
	var u domain.User
	var pwHash string
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, username, display_name, role, password_hash, created_at, updated_at FROM users WHERE username = ?`,
		strings.TrimSpace(username),
	).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &pwHash, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.Unauthorized("invalid username or password")
	}
	if err != nil {
		return domain.User{}, err
	}
	ok, err := VerifyPassword(password, pwHash)
	if err != nil || !ok {
		return domain.User{}, domain.Unauthorized("invalid username or password")
	}
	return u, nil
}

// CreateSession generates an opaque 32-byte session token and stores its SHA-256 digest.
func (s *Service) CreateSession(ctx context.Context, userID int64) (string, time.Time, error) {
	raw, err := randomTokenHex(32)
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt := time.Now().UTC().Add(s.sessionTTL)
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
			hashToken(raw), userID, expiresAt.Format(time.RFC3339Nano))
		return err
	})
	return raw, expiresAt, err
}

func (s *Service) ValidateSession(ctx context.Context, rawToken string) (domain.User, error) {
	if strings.TrimSpace(rawToken) == "" {
		return domain.User{}, domain.Unauthorized("missing session")
	}
	var u domain.User
	var expiresRaw string
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.created_at, u.updated_at, s.expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?
	`, hashToken(rawToken)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.UpdatedAt, &expiresRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.Unauthorized("invalid session")
	}
	if err != nil {
		return domain.User{}, err
	}
	exp, err := time.Parse(time.RFC3339Nano, expiresRaw)
	if err != nil || time.Now().UTC().After(exp) {
		_ = s.DeleteSession(ctx, rawToken)
		return domain.User{}, domain.Unauthorized("session expired")
	}
	return u, nil
}

func (s *Service) DeleteSession(ctx context.Context, rawToken string) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(rawToken))
		return err
	})
}

// CreateAPIKeyInput configures a new scoped bearer API/MCP key.
type CreateAPIKeyInput struct {
	UserID    int64    `json:"user_id"`
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresAt *string  `json:"expires_at"`
}

// CreatedAPIKey returns the key metadata alongside the one-time plaintext secret.
type CreatedAPIKey struct {
	Key    domain.APIKey `json:"key"`
	Secret string        `json:"secret"`
}

func (s *Service) CreateAPIKey(ctx context.Context, in CreateAPIKeyInput) (CreatedAPIKey, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedAPIKey{}, domain.InvalidInput("api key name is required")
	}
	scopes := normalizeScopes(in.Scopes)
	if len(scopes) == 0 {
		scopes = []string{"api", "mcp"}
	}
	secretHex, err := randomTokenHex(24)
	if err != nil {
		return CreatedAPIKey{}, err
	}
	rawKey := "arm_" + secretHex
	prefix := rawKey[:12]

	var id int64
	err = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO api_keys (user_id, name, key_prefix, key_hash, scopes, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
			in.UserID, name, prefix, hashToken(rawKey), strings.Join(scopes, ","), in.ExpiresAt)
		if err != nil {
			return domain.MapSQLiteError(err, "create api key")
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return CreatedAPIKey{}, err
	}
	key, err := s.GetAPIKey(ctx, id)
	if err != nil {
		return CreatedAPIKey{}, err
	}
	return CreatedAPIKey{Key: key, Secret: rawKey}, nil
}

func (s *Service) GetAPIKey(ctx context.Context, id int64) (domain.APIKey, error) {
	var k domain.APIKey
	var scopeStr string
	var lastUsed, expires sql.NullString
	err := s.store.Reader().QueryRowContext(ctx,
		`SELECT id, user_id, name, key_prefix, scopes, last_used_at, expires_at, created_at FROM api_keys WHERE id = ?`, id,
	).Scan(&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &scopeStr, &lastUsed, &expires, &k.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.APIKey{}, domain.NotFound("api_key", id)
	}
	if err != nil {
		return domain.APIKey{}, err
	}
	k.Scopes = splitScopes(scopeStr)
	if lastUsed.Valid {
		v := lastUsed.String
		k.LastUsedAt = &v
	}
	if expires.Valid {
		v := expires.String
		k.ExpiresAt = &v
	}
	return k, nil
}

func (s *Service) ListAPIKeys(ctx context.Context, userID int64) ([]domain.APIKey, error) {
	rows, err := s.store.Reader().QueryContext(ctx,
		`SELECT id, user_id, name, key_prefix, scopes, last_used_at, expires_at, created_at FROM api_keys WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []domain.APIKey{}
	for rows.Next() {
		var k domain.APIKey
		var scopeStr string
		var lastUsed, expires sql.NullString
		if err := rows.Scan(&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &scopeStr, &lastUsed, &expires, &k.CreatedAt); err != nil {
			return nil, err
		}
		k.Scopes = splitScopes(scopeStr)
		if lastUsed.Valid {
			v := lastUsed.String
			k.LastUsedAt = &v
		}
		if expires.Valid {
			v := expires.String
			k.ExpiresAt = &v
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Service) DeleteAPIKey(ctx context.Context, id int64) error {
	return s.store.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM api_keys WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return domain.NotFound("api_key", id)
		}
		return nil
	})
}

// ValidateAPIKey verifies a bearer token and checks whether requiredScope is granted.
func (s *Service) ValidateAPIKey(ctx context.Context, rawKey, requiredScope string) (domain.User, []string, error) {
	if strings.TrimSpace(rawKey) == "" {
		return domain.User{}, nil, domain.Unauthorized("missing api key")
	}
	var u domain.User
	var keyID int64
	var scopeStr string
	var expires sql.NullString
	err := s.store.Reader().QueryRowContext(ctx, `
		SELECT k.id, k.scopes, k.expires_at, u.id, u.username, u.display_name, u.role, u.created_at, u.updated_at
		FROM api_keys k
		JOIN users u ON u.id = k.user_id
		WHERE k.key_hash = ?
	`, hashToken(rawKey)).Scan(&keyID, &scopeStr, &expires, &u.ID, &u.Username, &u.DisplayName, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, nil, domain.Unauthorized("invalid api key")
	}
	if err != nil {
		return domain.User{}, nil, err
	}
	if expires.Valid && expires.String != "" {
		if exp, err := time.Parse(time.RFC3339, expires.String); err == nil && time.Now().UTC().After(exp) {
			return domain.User{}, nil, domain.Unauthorized("api key expired")
		}
	}
	scopes := splitScopes(scopeStr)
	if requiredScope != "" && !hasScope(scopes, requiredScope) {
		return domain.User{}, nil, domain.Forbidden(fmt.Sprintf("api key lacks required scope %q", requiredScope))
	}
	// Best-effort last_used update without blocking request latency on errors.
	_ = s.store.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE api_keys SET last_used_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, keyID)
		return err
	})
	return u, scopes, nil
}

// Settings helpers
func (s *Service) GetAllSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.store.Reader().QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (s *Service) GetSetting(ctx context.Context, key, fallback string) string {
	var v string
	err := s.store.Reader().QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if err != nil || v == "" {
		return fallback
	}
	return v
}

func (s *Service) GetSettingInt(ctx context.Context, key string, fallback int) int {
	raw := s.GetSetting(ctx, key, "")
	if raw == "" {
		return fallback
	}
	if n, err := strconv.Atoi(raw); err == nil {
		return n
	}
	return fallback
}

func (s *Service) GetSettingBool(ctx context.Context, key string, fallback bool) bool {
	raw := s.GetSetting(ctx, key, "")
	if raw == "" {
		return fallback
	}
	if b, err := strconv.ParseBool(raw); err == nil {
		return b
	}
	return fallback
}

func (s *Service) SetSettings(ctx context.Context, kv map[string]string) error {
	if len(kv) == 0 {
		return nil
	}
	err := s.store.WithTx(ctx, func(tx *sql.Tx) error {
		for k, v := range kv {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO settings (key, value, updated_at)
				VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
				ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
			`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && s.events != nil {
		s.events.Publish("settings.updated", kv)
	}
	return err
}

// EnsureCalendarToken returns (or lazily generates) the secret token for the .ics feed.
func (s *Service) EnsureCalendarToken(ctx context.Context) (string, error) {
	if tok := s.GetSetting(ctx, "calendar_share_token", ""); tok != "" {
		return tok, nil
	}
	tok, err := randomTokenHex(24)
	if err != nil {
		return "", err
	}
	if err := s.SetSettings(ctx, map[string]string{"calendar_share_token": tok}); err != nil {
		return "", err
	}
	return tok, nil
}

func normalizeScopes(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.ToLower(strings.TrimSpace(s))
		switch s {
		case "api", "mcp", "ical", "readonly":
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

func splitScopes(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return normalizeScopes(strings.Split(raw, ","))
}

func hasScope(scopes []string, required string) bool {
	for _, s := range scopes {
		if s == required {
			return true
		}
	}
	return false
}
