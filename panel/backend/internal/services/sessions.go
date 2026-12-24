package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"mtproxy/internal/utils"
)

type Session struct {
	Username string    `json:"username"`
	CSRF     string    `json:"csrf"`
	Created  time.Time `json:"created"`
}

// SessionStore abstracts Redis-backed sessions with an in-memory fallback
// (used only when Redis is unreachable at startup; logged loudly).
type SessionStore interface {
	Create(ctx context.Context, username string) (token string, sess Session, err error)
	Get(ctx context.Context, token string) (*Session, error)
	Delete(ctx context.Context, token string) error
	RevokeUser(ctx context.Context, username string) error
	RevokeAll(ctx context.Context) error
	Ping(ctx context.Context) error
	Backend() string
}

const (
	sessionPrefix = "mtproxy:session:"
	userIndexPref = "mtproxy:user_sessions:"
)

// hashToken: only the SHA-256 of a session token is stored server-side, so
// a leaked Redis dump does not hand out usable session cookies.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// --- Redis implementation ---

type RedisSessions struct {
	rdb *redis.Client
	ttl time.Duration
}

func NewRedisSessions(url string, ttl time.Duration) (*RedisSessions, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_URL: %w", err)
	}
	return &RedisSessions{rdb: redis.NewClient(opts), ttl: ttl}, nil
}

func (s *RedisSessions) Backend() string { return "redis" }
func (s *RedisSessions) Ping(ctx context.Context) error {
	return s.rdb.Ping(ctx).Err()
}

func (s *RedisSessions) Create(ctx context.Context, username string) (string, Session, error) {
	token, err := utils.RandomHex(32)
	if err != nil {
		return "", Session{}, err
	}
	csrf, err := utils.RandomHex(32)
	if err != nil {
		return "", Session{}, err
	}
	sess := Session{Username: username, CSRF: csrf, Created: time.Now().UTC()}
	data, _ := json.Marshal(sess)
	pipe := s.rdb.TxPipeline()
	pipe.Set(ctx, sessionPrefix+hashToken(token), data, s.ttl)
	pipe.SAdd(ctx, userIndexPref+strings.ToLower(username), hashToken(token))
	pipe.Expire(ctx, userIndexPref+strings.ToLower(username), s.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", Session{}, err
	}
	return token, sess, nil
}

func (s *RedisSessions) Get(ctx context.Context, token string) (*Session, error) {
	data, err := s.rdb.Get(ctx, sessionPrefix+hashToken(token)).Bytes()
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *RedisSessions) Delete(ctx context.Context, token string) error {
	if sess, err := s.Get(ctx, token); err == nil {
		_ = s.rdb.SRem(ctx, userIndexPref+strings.ToLower(sess.Username), hashToken(token)).Err()
	}
	return s.rdb.Del(ctx, sessionPrefix+hashToken(token)).Err()
}

func (s *RedisSessions) RevokeUser(ctx context.Context, username string) error {
	key := userIndexPref + strings.ToLower(username)
	tokens, err := s.rdb.SMembers(ctx, key).Result()
	if err != nil {
		return err
	}
	pipe := s.rdb.TxPipeline()
	for _, t := range tokens {
		pipe.Del(ctx, sessionPrefix+t)
	}
	pipe.Del(ctx, key)
	_, err = pipe.Exec(ctx)
	return err
}

func (s *RedisSessions) RevokeAll(ctx context.Context) error {
	for _, pattern := range []string{sessionPrefix + "*", userIndexPref + "*"} {
		iter := s.rdb.Scan(ctx, 0, pattern, 500).Iterator()
		pipe := s.rdb.TxPipeline()
		n := 0
		for iter.Next(ctx) {
			pipe.Del(ctx, iter.Val())
			n++
			if n >= 500 {
				if _, err := pipe.Exec(ctx); err != nil {
					return err
				}
				pipe = s.rdb.TxPipeline()
				n = 0
			}
		}
		if err := iter.Err(); err != nil {
			return err
		}
		if n > 0 {
			if _, err := pipe.Exec(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// --- In-memory fallback ---

type MemorySessions struct {
	mu   sync.Mutex
	ttl  time.Duration
	byID map[string]Session
	exp  map[string]time.Time
}

func NewMemorySessions(ttl time.Duration) *MemorySessions {
	return &MemorySessions{ttl: ttl, byID: map[string]Session{}, exp: map[string]time.Time{}}
}

func (s *MemorySessions) Backend() string { return "memory" }
func (s *MemorySessions) Ping(ctx context.Context) error {
	return fmt.Errorf("redis unavailable; in-memory session fallback active")
}

func (s *MemorySessions) Create(ctx context.Context, username string) (string, Session, error) {
	token, err := utils.RandomHex(32)
	if err != nil {
		return "", Session{}, err
	}
	csrf, err := utils.RandomHex(32)
	if err != nil {
		return "", Session{}, err
	}
	sess := Session{Username: username, CSRF: csrf, Created: time.Now().UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, exp := range s.exp {
		if now.After(exp) {
			delete(s.byID, id)
			delete(s.exp, id)
		}
	}
	s.byID[token] = sess
	s.exp[token] = time.Now().Add(s.ttl)
	return token, sess, nil
}

func (s *MemorySessions) Get(ctx context.Context, token string) (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[token]
	if !ok || time.Now().After(s.exp[token]) {
		delete(s.byID, token)
		delete(s.exp, token)
		return nil, fmt.Errorf("session not found")
	}
	return &sess, nil
}

func (s *MemorySessions) Delete(ctx context.Context, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, token)
	delete(s.exp, token)
	return nil
}

func (s *MemorySessions) RevokeUser(ctx context.Context, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, sess := range s.byID {
		if strings.EqualFold(sess.Username, username) {
			delete(s.byID, token)
			delete(s.exp, token)
		}
	}
	return nil
}

func (s *MemorySessions) RevokeAll(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID = map[string]Session{}
	s.exp = map[string]time.Time{}
	return nil
}

// NewSessionStore connects to Redis; on failure it falls back to memory
// sessions so the panel still runs (with a loud warning), while /ready
// honestly reports redis:false.
func NewSessionStore(ctx context.Context, redisURL string, ttl time.Duration, log *slog.Logger) SessionStore {
	rs, err := NewRedisSessions(redisURL, ttl)
	if err == nil {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := rs.Ping(pingCtx); err == nil {
			log.Info("sessions backend: redis")
			return rs
		} else {
			log.Warn("redis unreachable; falling back to in-memory sessions (sessions will not survive restart)", "error", err)
		}
	} else {
		log.Warn("redis config invalid; falling back to in-memory sessions", "error", err)
	}
	return NewMemorySessions(ttl)
}
