//go:build integration

package database_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	sqlcdb "github.com/rian/infinite_brain/db/sqlc"
)

const (
	uniqueViolation = "23505"
	checkViolation  = "23514"
)

// swarm is a seeded project with one executing initiative, one repository, and one agent.
type swarm struct {
	t            *testing.T
	db           sqlcdb.DBTX
	projectID    uuid.UUID
	initiativeID uuid.UUID
	repositoryID uuid.UUID
	agentID      uuid.UUID
}

func seedSwarm(t *testing.T, db sqlcdb.DBTX) *swarm {
	t.Helper()
	s := &swarm{t: t, db: db, projectID: uuid.New(), initiativeID: uuid.New(), agentID: uuid.New()}
	s.exec(`INSERT INTO projects (id, slug, name) VALUES ($1, $2, 'Pilot')`, s.projectID, s.projectID.String())
	s.exec(`INSERT INTO initiatives (id, project_id, initiative_key, title, raw_input, status)
	        VALUES ($1, $2, 'INIT-1', 'Invoices', 'raw', 'executing')`, s.initiativeID, s.projectID)
	s.exec(`INSERT INTO agent_identities (id, name, kind, token_hash) VALUES ($1, 'coder', 'cli', $2)`,
		s.agentID, s.agentID.String())
	s.repositoryID = s.addRepository("backend")
	return s
}

func (s *swarm) exec(sql string, args ...any) {
	s.t.Helper()
	if _, err := s.db.Exec(s.t.Context(), sql, args...); err != nil {
		s.t.Fatalf("exec %q: %v", sql, err)
	}
}

func (s *swarm) addRepository(name string) uuid.UUID {
	s.t.Helper()
	repo, err := sqlcdb.New(s.db).AddRepository(context.Background(), sqlcdb.AddRepositoryParams{
		ProjectID: s.projectID, Name: name, Provider: "github", RemoteUrl: "https://example.test/" + name, DefaultBranch: "main",
	})
	if err != nil {
		s.t.Fatalf("AddRepository: %v", err)
	}
	return repo.ID
}

type taskSeed struct {
	key            string
	wave           int
	repositoryID   uuid.UUID
	writeScope     []string
	exclusiveLocks []string
}

func (s *swarm) addReadyTask(seed *taskSeed) {
	s.t.Helper()
	repositoryID := seed.repositoryID
	if repositoryID == uuid.Nil {
		repositoryID = s.repositoryID
	}
	s.exec(`INSERT INTO tasks (project_id, initiative_id, repository_id, task_key, title, status, wave, write_scope, exclusive_locks)
	        VALUES ($1, $2, $3, $4, 'task', 'ready', $5, coalesce($6::text[], '{}'), coalesce($7::text[], '{}'))`,
		s.projectID, s.initiativeID, repositoryID, seed.key, seed.wave, seed.writeScope, seed.exclusiveLocks)
}

// claim runs the full claim sequence for the next task inside db and returns its key.
func (s *swarm) claim(db sqlcdb.DBTX, leaseTTL time.Duration) (string, error) {
	if err := sqlcdb.New(db).LockTaskClaims(context.Background()); err != nil {
		return "", fmt.Errorf("locking claims: %w", err)
	}
	return s.claimWithoutLock(db, leaseTTL)
}

func (s *swarm) claimWithoutLock(db sqlcdb.DBTX, leaseTTL time.Duration) (string, error) {
	ctx := context.Background()
	q := sqlcdb.New(db)
	task, err := q.PickNextClaimableTask(ctx, sqlcdb.PickNextClaimableTaskParams{})
	if err != nil {
		return "", fmt.Errorf("picking task: %w", err)
	}
	if task, err = q.MarkTaskClaimed(ctx, task.ID); err != nil {
		return "", fmt.Errorf("marking task claimed: %w", err)
	}
	lease, err := q.CreateTaskLease(ctx, sqlcdb.CreateTaskLeaseParams{
		TaskID: task.ID, AgentID: s.agentID, FencingToken: task.FencingToken,
		AttemptNumber: task.Attempts, ExpiresAt: time.Now().Add(leaseTTL),
	})
	if err != nil {
		return "", fmt.Errorf("creating lease: %w", err)
	}
	for kind, keys := range map[string][]string{"logical": task.ExclusiveLocks, "write_scope": task.WriteScope} {
		for _, key := range keys {
			if _, err := q.InsertResourceLock(ctx, sqlcdb.InsertResourceLockParams{
				ProjectID: s.projectID, RepositoryID: task.RepositoryID, LeaseID: lease.ID, LockKind: kind, ResourceKey: key,
			}); err != nil {
				return "", fmt.Errorf("locking %s %q: %w", kind, key, err)
			}
		}
	}
	return task.TaskKey, nil
}

func (s *swarm) mustClaim(want string) {
	s.t.Helper()
	if got, err := s.claim(s.db, time.Minute); err != nil || got != want {
		s.t.Fatalf("claim = (%q, %v), want %q", got, err, want)
	}
}

// inRollbackTx runs fn against a seeded swarm whose data is discarded afterwards.
func inRollbackTx(t *testing.T, pool *pgxpool.Pool, fn func(*testing.T, *swarm)) {
	t.Helper()
	tx := beginTx(t, pool)
	fn(t, seedSwarm(t, tx))
}

func beginTx(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	ctx := context.WithoutCancel(t.Context()) // The rollback runs after t.Context() is cancelled.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	return tx
}

func hasPGCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

func TestPickNextClaimableTask_OnlyHandsOutWorkInProgress(t *testing.T) {
	pool := newMigratedPool(t)
	tests := []struct {
		name          string
		stop          string
		wantClaimable bool
	}{
		{"executing initiative", `SELECT 1`, true},
		{"verifying initiative", `UPDATE initiatives SET status = 'verifying'`, true},
		{"cancelled initiative", `UPDATE initiatives SET status = 'cancelled'`, false},
		{"initiative still waiting at gate 2", `UPDATE initiatives SET status = 'awaiting_plan_review'`, false},
		{"paused initiative", `UPDATE initiatives SET status = 'paused', paused_from_status = 'executing'`, false},
		{"archived project", `UPDATE projects SET archived_at = now()`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
				s.addReadyTask(&taskSeed{key: "T1"})
				s.exec(tt.stop)
				key, err := s.claim(s.db, time.Minute)
				if tt.wantClaimable && err != nil {
					t.Fatalf("claim: %v, want T1", err)
				}
				if !tt.wantClaimable && !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("claim = (%q, %v), want no rows", key, err)
				}
			})
		})
	}
}

func TestPickNextClaimableTask_SkipsConflictsWithoutStarvingOtherTasks(t *testing.T) {
	pool := newMigratedPool(t)

	t.Run("overlapping write_scope", func(t *testing.T) {
		inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
			s.addReadyTask(&taskSeed{key: "billing", wave: 1, writeScope: []string{"internal/billing/**"}})
			s.addReadyTask(&taskSeed{key: "invoice", wave: 2, writeScope: []string{"docs/a.md", "internal/billing/invoice.go"}})
			s.addReadyTask(&taskSeed{key: "auth", wave: 3, writeScope: []string{"internal/auth/**"}})
			s.mustClaim("billing")
			s.mustClaim("auth")
		})
	})
	t.Run("same write_scope in another repository", func(t *testing.T) {
		inRollbackTx(t, pool, func(_ *testing.T, s *swarm) {
			s.addReadyTask(&taskSeed{key: "be", wave: 1, writeScope: []string{"src/**"}})
			s.addReadyTask(&taskSeed{key: "fe", wave: 2, writeScope: []string{"src/**"}, repositoryID: s.addRepository("frontend")})
			s.mustClaim("be")
			s.mustClaim("fe")
		})
	})
	t.Run("same exclusive lock", func(t *testing.T) {
		inRollbackTx(t, pool, func(_ *testing.T, s *swarm) {
			s.addReadyTask(&taskSeed{key: "qa-1", wave: 1, exclusiveLocks: []string{"env:qa"}})
			s.addReadyTask(&taskSeed{key: "qa-2", wave: 2, exclusiveLocks: []string{"env:qa"}})
			s.addReadyTask(&taskSeed{key: "free", wave: 3})
			s.mustClaim("qa-1")
			s.mustClaim("free")
		})
	})
}

func TestWriteScopesOverlap(t *testing.T) {
	pool := newMigratedPool(t)
	tests := []struct {
		a, b string
		want bool
	}{
		{"internal/billing/**", "internal/billing/**", true},
		{"internal/billing/**", "internal/billing/invoice.go", true},
		{"internal/**", "internal/billing/sub/**", true},
		{"db/migrations/*billing*.sql", "db/migrations/*auth*.sql", true}, // One name can match both.
		{"./internal/billing/**", " internal/billing/calc.go", true},
		{"././internal//billing/./**", "internal/billing/calc.go", true},
		{"internal/*/**", "internal/billing/sub/calc.go", true},
		{"internal/**/a.go", "internal/a.go", true},
		{"  ", "docs/readme.md", false},
		{"./", "**", false},
		{"a/../**", "a/b.go", false},
		{"\tinternal/billing/**", "internal/billing/a.go", true},
		{"**", "docs/readme.md", true},
		{"internal/[ab]/x.go", "internal/a/x.go", true},
		{"internal/billing/**", "internal/auth/**", false},
		{"internal/billing/**", "internal/billing2/**", false},
		{"cmd/ib/main.go", "cmd/server/main.go", false},
	}

	for _, tt := range tests {
		t.Run(tt.a+" vs "+tt.b, func(t *testing.T) {
			var forward, backward bool
			if err := pool.QueryRow(context.Background(),
				`SELECT write_scopes_overlap($1, $2), write_scopes_overlap($2, $1)`, tt.a, tt.b,
			).Scan(&forward, &backward); err != nil {
				t.Fatalf("query: %v", err)
			}
			if forward != tt.want || backward != tt.want {
				t.Errorf("overlap = %v (reversed %v), want %v", forward, backward, tt.want)
			}
		})
	}
}

// raceClaims starts a second claim while the first is still uncommitted, commits the first once
// the second is waiting on it, and returns the second claim's result.
func raceClaims(t *testing.T, pool *pgxpool.Pool, claim func(sqlcdb.DBTX, time.Duration) (string, error)) (string, error) {
	t.Helper()
	ctx := context.Background()
	type result struct {
		key string
		err error
	}

	first, second := beginTx(t, pool), beginTx(t, pool)
	if _, err := claim(first, time.Minute); err != nil {
		t.Fatalf("first claim: %v", err)
	}
	done := make(chan result, 1)
	go func() {
		key, err := claim(second, time.Minute)
		done <- result{key, err}
	}()

	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE NOT granted`).Scan(&waiting); err != nil {
			t.Fatalf("reading pg_locks: %v", err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			r := <-done
			t.Fatalf("second claim = (%q, %v) without waiting for the first", r.key, r.err)
		}
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatalf("commit first claim: %v", err)
	}
	r := <-done
	return r.key, r.err
}

// The database itself refuses a second holder, even for a caller that skipped LockTaskClaims.
func TestResourceLocks_ExclusiveLockHasOneHolder(t *testing.T) {
	pool := newMigratedPool(t)
	s := seedSwarm(t, pool)
	s.addReadyTask(&taskSeed{key: "qa-1", exclusiveLocks: []string{"env:qa"}})
	s.addReadyTask(&taskSeed{key: "qa-2", exclusiveLocks: []string{"env:qa"}})

	if key, err := raceClaims(t, pool, s.claimWithoutLock); !hasPGCode(err, uniqueViolation) {
		t.Fatalf("second claim = (%q, %v), want unique violation", key, err)
	}
}

func TestClaim_ConcurrentClaimsNeverShareWriteScope(t *testing.T) {
	pool := newMigratedPool(t)
	s := seedSwarm(t, pool)
	s.addReadyTask(&taskSeed{key: "billing", wave: 1, writeScope: []string{"internal/billing/**"}})
	s.addReadyTask(&taskSeed{key: "invoice", wave: 2, writeScope: []string{"internal/billing/invoice.go"}})
	s.addReadyTask(&taskSeed{key: "auth", wave: 3, writeScope: []string{"internal/auth/**"}})

	if key, err := raceClaims(t, pool, s.claim); err != nil || key != "auth" {
		t.Fatalf("second claim = (%q, %v), want auth", key, err)
	}
}

func TestRenewTaskLease_OnlyExtendsLiveOwnership(t *testing.T) {
	pool := newMigratedPool(t)
	for _, tt := range []struct {
		name    string
		change  string
		renewed bool
	}{
		{"live heartbeat", "SELECT 1", true},
		{"expired before cleanup", "UPDATE task_leases SET expires_at = now() - interval '1 minute'", false},
		{"at expiration", "UPDATE task_leases SET expires_at = now()", false},
		{"expires during the transaction", "UPDATE task_leases SET expires_at = clock_timestamp()", false},
		{"old fence", "UPDATE task_leases SET fencing_token = fencing_token + 1", false},
		{"different agent", `WITH other AS (
			INSERT INTO agent_identities (name, kind, token_hash) VALUES ('other', 'cli', 'other') RETURNING id
		)
		UPDATE task_leases SET agent_id = (SELECT id FROM other)`, false},
		{"released", "UPDATE task_leases SET status = 'released'", false},
		{"delayed heartbeat cannot shorten lease", "UPDATE task_leases SET expires_at = now() + interval '10 minutes'", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
				s.addReadyTask(&taskSeed{key: "T1"})
				s.mustClaim("T1")
				req := sqlcdb.RenewTaskLeaseParams{AgentID: s.agentID}
				err := s.db.QueryRow(t.Context(), `SELECT id, fencing_token, now() + interval '5 minutes'
					FROM task_leases WHERE agent_id = $1`, s.agentID).Scan(&req.ID, &req.FencingToken, &req.ExpiresAt)
				if err != nil {
					t.Fatal(err)
				}
				s.exec(tt.change)
				got, err := sqlcdb.New(s.db).RenewTaskLease(t.Context(), req)
				if tt.renewed {
					if err != nil || !got.ExpiresAt.Equal(req.ExpiresAt) {
						t.Fatalf("renewal = (%v, %v), want expiry %v", got.ExpiresAt, err, req.ExpiresAt)
					}
				} else if !errors.Is(err, pgx.ErrNoRows) {
					t.Fatalf("renewal = (%v, %v), want no rows", got.ExpiresAt, err)
				}
			})
		})
	}
}

func TestExpireStaleLeases_ReleasesLocksForOtherTasks(t *testing.T) {
	pool := newMigratedPool(t)
	inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
		s.addReadyTask(&taskSeed{key: "qa-1", wave: 1, exclusiveLocks: []string{"env:qa"}, writeScope: []string{"qa/**"}})
		s.addReadyTask(&taskSeed{key: "qa-2", wave: 2, exclusiveLocks: []string{"env:qa"}, writeScope: []string{"qa/**"}})
		s.mustClaim("qa-1")
		s.exec("UPDATE task_leases SET expires_at = now()")

		expired, err := sqlcdb.New(s.db).ExpireStaleLeases(context.Background())
		if err != nil || len(expired) != 1 {
			t.Fatalf("ExpireStaleLeases = (%v, %v), want one lease", expired, err)
		}
		s.mustClaim("qa-2")
	})
}

func TestQueries_OmittedListsMeanNoFilter(t *testing.T) {
	pool := newMigratedPool(t)

	t.Run("claim without project_ids or capabilities", func(t *testing.T) {
		inRollbackTx(t, pool, func(_ *testing.T, s *swarm) {
			s.addReadyTask(&taskSeed{key: "T1"})
			s.mustClaim("T1")
		})
	})
	t.Run("business rule created and listed without domains", func(t *testing.T) {
		inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
			q := sqlcdb.New(s.db)
			rule, err := q.CreateBusinessRule(t.Context(), sqlcdb.CreateBusinessRuleParams{
				ProjectID: s.projectID, RuleKey: "BR-1", Title: "Net 30", Severity: "should",
			})
			if err != nil {
				t.Fatalf("CreateBusinessRule: %v", err)
			}
			if _, err := q.InsertBusinessRuleVersion(t.Context(), sqlcdb.InsertBusinessRuleVersionParams{
				BusinessRuleID: rule.ID, Version: rule.CurrentVersion, Statement: "Invoices are net 30", ContentHash: "h",
			}); err != nil {
				t.Fatalf("InsertBusinessRuleVersion: %v", err)
			}
			rules, err := q.ListActiveRulesForContext(t.Context(), sqlcdb.ListActiveRulesForContextParams{ProjectID: s.projectID})
			if err != nil || len(rules) != 1 {
				t.Fatalf("ListActiveRulesForContext = (%d rules, %v), want 1", len(rules), err)
			}
		})
	})
	t.Run("guidelines listed without domains", func(t *testing.T) {
		inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
			guidelineID := uuid.New()
			s.exec(`INSERT INTO guidelines (id, project_id, slug, title, category, severity)
			        VALUES ($1, $2, 'g', 'Guideline', 'coding', 'should')`, guidelineID, s.projectID)
			s.exec(`INSERT INTO guideline_versions (guideline_id, version, body, content_hash) VALUES ($1, 1, 'b', 'h')`, guidelineID)
			got, err := sqlcdb.New(s.db).ListActiveGuidelinesForContext(t.Context(), sqlcdb.ListActiveGuidelinesForContextParams{ProjectID: &s.projectID})
			if err != nil || len(got) != 1 {
				t.Fatalf("ListActiveGuidelinesForContext = (%d, %v), want 1", len(got), err)
			}
		})
	})
}

func TestInitiatives_PausedStatusRemembersWhereItStopped(t *testing.T) {
	pool := newMigratedPool(t)
	tests := []struct {
		name    string
		sql     string
		wantErr bool
	}{
		{"pause with origin", `UPDATE initiatives SET status = 'paused', paused_from_status = 'executing'`, false},
		{"pause without origin", `UPDATE initiatives SET status = 'paused'`, true},
		{"origin without pause", `UPDATE initiatives SET paused_from_status = 'executing'`, true},
		{"origin that cannot be paused", `UPDATE initiatives SET status = 'paused', paused_from_status = 'done'`, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inRollbackTx(t, pool, func(t *testing.T, s *swarm) {
				_, err := s.db.Exec(context.Background(), tt.sql)
				if tt.wantErr && !hasPGCode(err, checkViolation) {
					t.Fatalf("err = %v, want check violation", err)
				}
				if !tt.wantErr && err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})
		})
	}
}
