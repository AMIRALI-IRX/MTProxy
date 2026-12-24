package services

import (
	"context"
	"log/slog"
	"time"

	"mtproxy/internal/config"
	"mtproxy/internal/models"
	"mtproxy/internal/repositories"
	"mtproxy/internal/utils"
)

// Sampler is the central background goroutine: expiry enforcement (expired
// proxies lose their secret via a redeployment to their node), aggregate
// sampling from node-agent metrics, and scheduled auto-backups. The central
// panel itself runs no proxy containers.
type Sampler struct {
	DB      *repositories.DB
	Backups *BackupService
	Cfg     *config.Config
	Log     *slog.Logger
}

func (s *Sampler) Run(ctx context.Context) {
	s.Log.Info("sampler started")
	for {
		settings := LoadSettings(ctx, s.DB, s.Cfg)
		s.tick(ctx, settings)
		interval := time.Duration(settings.SampleInterval) * time.Second
		if interval < 15*time.Second {
			interval = 15 * time.Second
		}
		select {
		case <-ctx.Done():
			s.Log.Info("sampler stopped")
			return
		case <-time.After(interval):
		}
	}
}

func (s *Sampler) tick(ctx context.Context, settings models.Settings) {
	defer func() {
		if r := recover(); r != nil {
			s.Log.Error("sampler tick panicked; continuing", "panic", r)
		}
	}()
	// 1. Expiry enforcement: redeploy affected nodes without the secret.
	// Under the mutation lock so the expiry deployment cannot be queued
	// with a desired state older than a concurrent panel edit.
	_ = s.DB.WithAdvisoryLock(ctx, repositories.MutationLockKey, func() error {
		if nodeIDs, err := s.DB.ExpireOverdueNodes(ctx); err == nil && len(nodeIDs) > 0 {
			s.Log.Info("expired subscriptions enforced", "nodes", nodeIDs)
			s.DB.Audit(ctx, "system", "subscription.expire", "", "ok", "")
			res := ReconcileNodes(ctx, s.DB, settings, nodeIDs)
			s.Log.Info("expiry redeployment queued", "detail", res.Detail)
		}
		return nil
	})

	// 2. Aggregate sample from node agents' latest metrics + central host.
	host := utils.ReadHostMetrics()
	sample := models.Sample{HostCPU: host.CPUPercent, HostMem: host.MemPercent}
	if nodes, err := s.DB.ListNodes(ctx); err == nil {
		for i := range nodes {
			DecorateNodeStatus(&nodes[i])
			m := nodes[i].Metrics
			if m == nil || (nodes[i].Status != "online" && nodes[i].Status != "degraded") {
				continue
			}
			if m.ProxyRunning {
				sample.Running = true
			}
			sample.CPU += m.CPUPct
			sample.Mem += m.RAMPct
			sample.NetIn += m.NetIn
			sample.NetOut += m.NetOut
		}
	}
	if err := s.DB.InsertSample(ctx, sample); err != nil {
		s.Log.Warn("insert sample failed", "error", err)
	}
	s.DB.PruneSamples(ctx)
	s.DB.PruneNodeData(ctx)

	// 3. Scheduled auto-backup + retention (never deletes manual backups).
	if settings.AutoBackupEnabled {
		last := s.Backups.LastAutoBackup()
		due := last.IsZero() || time.Since(last) >= time.Duration(settings.AutoBackupHours)*time.Hour
		if due {
			info, err := s.Backups.Create(ctx, "auto", settings.BackupEncrypt)
			if err != nil {
				s.Log.Warn("auto-backup failed", "error", err)
				s.DB.Audit(ctx, "system", "backup.auto", "", "fail", "")
			} else {
				s.Log.Info("auto-backup created", "name", info.Name)
				s.DB.Audit(ctx, "system", "backup.auto", info.Name, "ok", "")
				s.Backups.PruneAutoBackups(settings.AutoBackupKeep)
			}
		}
	}
}
