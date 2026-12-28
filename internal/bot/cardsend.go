package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// SendCard sends a card image, using Markdown only when a keyboard requires it.
func (e *Env) SendCard(ctx context.Context, in *Inbound, r *Replier, card RenderedCard, keyboard *qqapi.Keyboard) error {
	return e.SendCardWithText(ctx, in, r, card, keyboard, "")
}

// SendCardWithText applies the shared caption, capability and fallback policy.
// Without a caption or enabled keyboard, it sends a media image directly.
func (e *Env) SendCardWithText(ctx context.Context, in *Inbound, r *Replier, card RenderedCard, keyboard *qqapi.Keyboard, caption string) (err error) {
	defer func() { e.recordStats(ctx, in, r, schedule.StatsStageCard, err) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	caption = strings.TrimSpace(caption)
	if card.URL != "" && (caption != "" || (e.Buttons && keyboard != nil)) {
		content := fmt.Sprintf("![课程表 #%dpx #%dpx](%s)", card.Width, card.Height, card.URL)
		content = withCardCaption(caption, content)
		start := time.Now()
		err = e.tryMarkdown(ctx, r, content, keyboard)
		if err == nil {
			r.markSend(start, r.renderDone)
			return nil
		}
		if !canFallbackReply(ctx, err) {
			return err
		}
		slog.Warn("card Markdown failed; falling back to media", "err", err)
	}
	// ReplyImage measures its final send; do not overwrite that duration.
	return r.ReplyImage(ctx, card.Path)
}

// tryMarkdown shares keyboard downgrade behavior between cards and day lists.
// It never records an intermediate attempt as a completed user reply.
func (e *Env) tryMarkdown(ctx context.Context, r *Replier, content string, keyboard *qqapi.Keyboard) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !e.Buttons {
		keyboard = nil
	}
	err := r.sendMarkdown(ctx, content, keyboard)
	if err != nil && keyboard != nil && canFallbackReply(ctx, err) {
		slog.Warn("keyboard Markdown failed; retrying without keyboard", "err", err)
		err = r.sendMarkdown(ctx, content, nil)
	}
	return err
}

// canFallbackReply prevents cancellation or budget exhaustion from starting
// another attempt, even when a lower layer returns a wrapped context error.
func canFallbackReply(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrPassiveLimit)
}

// SendDayMarkdown sends a day list with the common Markdown fallback policy.
func (e *Env) SendDayMarkdown(ctx context.Context, in *Inbound, r *Replier, markdown string) error {
	return e.SendDayMarkdownWithKeyboard(ctx, in, r, markdown, nil)
}

// SendDayMarkdownWithKeyboard downgrades keyboard Markdown to plain Markdown,
// then plain text, sharing cancellation and reply-budget rules with image cards.
func (e *Env) SendDayMarkdownWithKeyboard(ctx context.Context, in *Inbound, r *Replier, markdown string, keyboard *qqapi.Keyboard) error {
	err := e.tryMarkdown(ctx, r, markdown, keyboard)
	if err == nil || !canFallbackReply(ctx, err) {
		r.afterSend(ctx, schedule.StatsStageReply, err)
		return err
	}
	slog.Warn("day-list Markdown failed; falling back to text", "err", err)
	return r.Reply(ctx, strings.ReplaceAll(markdown, "**", ""))
}
