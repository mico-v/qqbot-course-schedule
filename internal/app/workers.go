package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/bot"
	"github.com/mico-v/qqbot-course-schedule/internal/render"
)

func (a *App) startWorkers(parent context.Context) error {
	ctx, cancel := context.WithCancel(parent)
	a.cancelWorker = cancel
	a.workers.Add(3)

	go func() {
		defer a.workers.Done()
		a.env.RefreshBotAvatar(ctx)
	}()
	go func() {
		defer a.workers.Done()
		panelCtx, panelCancel := context.WithTimeout(ctx, 30*time.Second)
		defer panelCancel()
		created, updated, err := bot.SyncPanels(panelCtx, a.env, a.handler)
		if err != nil {
			slog.Warn("同步指令面板失败", "err", err)
			return
		}
		slog.Info("指令面板同步完成", "created", created, "updated", updated)
	}()
	go func() {
		defer a.workers.Done()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			if err := render.PruneImages(ctx, a.env.ImagesDir, time.Now()); err != nil && ctx.Err() == nil {
				slog.Warn("image cleanup failed", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	if a.gateway != nil {
		a.workers.Add(1)
		go func() {
			defer a.workers.Done()
			slog.Info("WebSocket 网关接入已启用", "mode", a.config.EventMode)
			a.gateway.Run(ctx)
		}()
	}

	return nil
}
