package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// The input stream is gone. Reconcile independently of a canceled request.
// A failed lookup leaves the reservation intact for a later check.
func (s *Store) finishFailedUpload(p PendingUpload) {
	cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.RejectUpload(cleanup, p.Owner, p.ID)
}

// RejectUpload is for the caller that knows no more files will be sent.
// Published originals always take precedence over the reported failure.
func (s *Store) RejectUpload(ctx context.Context, owner, id string) error {
	p, err := loadUpload(ctx, s.db, owner, id)
	if err != nil {
		return err
	}
	return s.reconcileUpload(ctx, p, true)
}

func (s *Store) reconcileUpload(ctx context.Context, p PendingUpload, ended bool) error {
	switch p.State {
	case "pending":
		receipt, err := s.files.FindGalgameUpload(ctx, p.Owner, p.Project, p.ID, p.Fingerprint)
		if err != nil {
			if problem, ok := err.(*fault.Error); !ok || problem.Code != "upload_aborted" {
				return err
			}
		} else if receipt != nil {
			_, err = s.SettleUpload(ctx, p.Owner, p.ID, receipt)
			return err
		} else if !ended {
			return nil
		}
	case "reserved":
		if !ended {
			return nil
		}
	default:
		return nil
	}
	// Concurrent catalog reads can have observed the same aborted request.
	// Never overwrite a later settlement or silently accept a skipped write.
	return requireUploadWrite(s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='rejected',assertion='',checked_at=? WHERE owner_user_id=? AND id=? AND state IN (?, 'rejected')", now(), p.Owner, p.ID, p.State))
}

func (s *Store) ResumeUploads(ctx context.Context) error {
	return s.resumeUploads(ctx, false, " ORDER BY checked_at,id LIMIT 20")
}

func (s *Store) resumeProjectUploads(ctx context.Context, owner, projectID string) error {
	if _, err := project(ctx, s.db, owner, projectID); err != nil {
		return err
	}
	if err := s.resumeUploads(ctx, false, " AND owner_user_id=? AND project_id=? ORDER BY checked_at,id", owner, projectID); err != nil {
		return fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
	}
	return nil
}

// A receiver can publish after the initial reconciliation and before a second
// request acquires the business gate. Such files must not be renamed or scanned
// until their reserved category/path is projected exactly once.
func (s *Store) unsettledOriginals(ctx context.Context, owner, projectID string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM galgame_upload_intakes WHERE owner_user_id=? AND project_id=? AND state='pending'", owner, projectID)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, id := range keys {
		p, err := loadUpload(ctx, s.db, owner, id)
		if err != nil {
			return nil, err
		}
		if p.State != "pending" {
			continue
		}
		receipt, err := s.files.FindGalgameUpload(ctx, owner, projectID, id, p.Fingerprint)
		if problem, ok := err.(*fault.Error); ok && problem.Code == "upload_aborted" {
			continue
		}
		if err != nil {
			return nil, fault.New(503, "upload_unconfirmed", "素材上传回执仍在核对")
		}
		for _, a := range receipt {
			out[a.ID] = true
		}
	}
	return out, nil
}

func (s *Store) resumeUploads(ctx context.Context, exclusive bool, scope string, args ...any) error {
	rows, err := s.db.QueryContext(ctx, "SELECT owner_user_id,id FROM galgame_upload_intakes WHERE state='pending'"+scope, args...)
	if err != nil {
		return err
	}
	keys := [][2]string{}
	for rows.Next() {
		var key [2]string
		if err := rows.Scan(&key[0], &key[1]); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, key)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	var result error
	for _, key := range keys {
		p, err := loadUpload(ctx, s.db, key[0], key[1])
		if err == nil && p.State == "pending" {
			ended := exclusive && p.localInput && (p.Mode == "single" || p.Mode == "batch")
			err = s.reconcileUpload(ctx, p, ended)
		}
		_, touch := s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET checked_at=? WHERE owner_user_id=? AND id=? AND state='pending'", now(), key[0], key[1])
		if err != nil {
			result = fmt.Errorf("素材上传回执仍待核对: %w", err)
		}
		if touch != nil {
			result = touch
		}
	}
	return result
}

// RecoverUploadsExclusive runs before workers start. First let the local
// receiver finish or abort its own stages. Only a local file selection that
// cannot have a live sender may be closed when no receipt exists.
func (s *Store) RecoverUploadsExclusive(ctx context.Context) error {
	if err := s.files.RecoverGalgameUploadsExclusive(ctx); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE galgame_upload_intakes SET state='rejected',assertion='',checked_at=? WHERE state='reserved'", now()); err != nil {
		return err
	}
	return s.resumeUploads(ctx, true, " ORDER BY checked_at,id")
}

func (s *Store) RunUploads(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.ResumeUploads(ctx)
		}
	}
}
