package bot

import (
	"context"
	"image"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/qqapi"
	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

// Env carries everything the command handlers need.
type Env struct {
	Client        *qqapi.Client
	PanelStore    schedule.PanelStore
	Service       *schedule.Service
	Renderer      *render.Renderer
	DataDir       string
	ImagesDir     string
	FilesDir      string
	PublicBaseURL string
	// WakeUp fetches and imports WakeUp share codes. It is nil when the
	// feature is not configured, in which case those commands explain so.
	WakeUp WakeUpFetcher
	// Buttons enables markdown+keyboard card messages (platform invite only).
	Buttons bool
	// Now is overridable in tests.
	Now func() time.Time

	botAvatar     atomic.Pointer[image.RGBA]
	lastAvatarTry atomic.Int64
	avatarTrying  atomic.Bool

	lastStatsPrune atomic.Int64
	statsPruning   atomic.Bool

	avatarMu      sync.Mutex
	avatarCache   map[string]avatarCacheEntry
	avatarFlights map[string]*avatarFlight
	avatarSlots   chan struct{}

	rosterMu       sync.Mutex
	rosterAttempts map[string]time.Time
}

// RenderedCard is a card image ready to send, including the dimensions the
// platform must use when embedding it in a Markdown message.
type RenderedCard struct {
	Path   string
	URL    string
	Width  int
	Height int
	// Page and Pages describe image pagination; zero means a legacy single card.
	Page  int
	Pages int
}

const (
	botAvatarFetchTimeout   = 15 * time.Second
	botAvatarRetryInterval  = 5 * time.Minute
	groupRosterSyncInterval = 10 * time.Minute
)

// RefreshBotAvatar fetches the bot's own avatar once and caches it in memory
// (and on disk). Failures are logged and never block card rendering.
func (e *Env) RefreshBotAvatar(ctx context.Context) {
	if e == nil || e.Client == nil {
		return
	}
	info, err := e.Client.GetBotInfo(ctx)
	if err != nil {
		slog.Warn("获取机器人信息失败", "err", err)
		return
	}
	if avatar := render.FetchBotAvatar(ctx, info.Avatar, e.DataDir); avatar != nil {
		e.SetBotAvatar(avatar)
		slog.Info("机器人头像已缓存", "name", info.Username)
	}
}

// rowUserIDs flattens the user ids of several row groups.
func rowUserIDs(groups ...[]schedule.DayRow) []string {
	var ids []string
	for _, rows := range groups {
		for _, row := range rows {
			ids = append(ids, row.UserID)
		}
	}
	return ids
}

// EnsureBotAvatar schedules a background refresh when the avatar is missing,
// so a failed startup fetch self-heals. It never blocks and tries at most once
// per retry interval.
func (e *Env) EnsureBotAvatar() {
	if e == nil || e.Client == nil || e.BotAvatar() != nil {
		return
	}
	now := time.Now()
	if last := e.lastAvatarTry.Load(); last != 0 && now.Sub(time.Unix(0, last)) < botAvatarRetryInterval {
		return
	}
	if !e.avatarTrying.CompareAndSwap(false, true) {
		return
	}
	e.lastAvatarTry.Store(now.UnixNano())
	go func() {
		defer e.avatarTrying.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), botAvatarFetchTimeout)
		defer cancel()
		e.RefreshBotAvatar(ctx)
	}()
}

// SetBotAvatar stores the fetched bot avatar for card headers.
func (e *Env) SetBotAvatar(avatar *image.RGBA) {
	if e != nil {
		e.botAvatar.Store(avatar)
	}
}

// BotAvatar returns the cached bot avatar, or nil when unavailable.
func (e *Env) BotAvatar() image.Image {
	if e == nil {
		return nil
	}
	if avatar := e.botAvatar.Load(); avatar != nil {
		return avatar
	}
	return nil
}

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().In(schedule.LocalTZ)
}

// newReplier builds a replier for one inbound message with the recorder
// installed, so every send path reports its timing without the replier needing
// a back-reference to Env.
func (e *Env) newReplier(ctx context.Context, in *Inbound) *Replier {
	r := NewReplier(in, e.Client)
	return r.WithRecorder(ctx, e.recordStats)
}

// PublicImageURL builds the public URL of a generated card.
func (e *Env) PublicImageURL(name string) string {
	base := e.PublicBaseURLForLinks()
	if base == "" {
		return ""
	}
	return base + "/images/" + name
}

// PublicBaseURLForLinks returns the service origin used in public links.
// The WebUI setting wins over the config.json fallback.
func (e *Env) PublicBaseURLForLinks() string {
	if e == nil {
		return ""
	}
	if e.Service != nil {
		if settings, err := e.Service.BotSettings(); err == nil && settings.BaseURL != "" {
			return settings.BaseURL
		}
	}
	return strings.TrimRight(strings.TrimSpace(e.PublicBaseURL), "/")
}

// RenderDayMarkdown builds the day schedule as a markdown list. ok is false
// when the scope has no saved schedules at all.
func (e *Env) RenderDayMarkdown(ctx context.Context, in *Inbound, day time.Time) (string, bool, error) {
	members, err := e.ScheduleMembers(ctx, in)
	if err != nil {
		return "", false, err
	}
	text, ok, err := e.Service.BuildDayMarkdownForMembers(members, day, e.now())
	if err != nil || !ok {
		return "", ok, err
	}
	return text, true, nil
}

// ImagesDirectory returns the absolute images directory (for tests/tools).
func (e *Env) ImagesDirectory() string {
	if e.ImagesDir != "" {
		return e.ImagesDir
	}
	return filepath.Join(e.DataDir, "images")
}

// renderFooterText appends the render-timing placeholder to a card footer. The
// renderer substitutes the measured value while drawing, because the duration
// is not known until the card has been built.
func renderFooterText(footer string) string {
	suffix := render.FooterTimingPlaceholder
	if strings.TrimSpace(footer) == "" {
		return suffix
	}
	return footer + " · " + suffix
}

// renderStart is the origin the card's render timing is measured from: the
// moment the message arrived, falling back to the current call's start.
func renderStart(in *Inbound, fallback time.Time) time.Time {
	if in != nil {
		if at := in.ReceivedAt(); !at.IsZero() {
			return at
		}
	}
	return fallback
}

// statsPruneInterval is how often expired handling records are swept during
// message dispatch. The throttle keeps the sweep cheap.
const statsPruneInterval = time.Hour

// pruneStats drops handling records past their retention, at most once per
// statsPruneInterval. Failures are logged and never disturb dispatch.
func (e *Env) pruneStats(ctx context.Context, now time.Time) {
	if e == nil || e.Service == nil {
		return
	}
	last := e.lastStatsPrune.Load()
	if last != 0 && now.Sub(time.Unix(0, last)) < statsPruneInterval {
		return
	}
	if !e.statsPruning.CompareAndSwap(false, true) {
		return
	}
	defer e.statsPruning.Store(false)
	e.lastStatsPrune.Store(now.UnixNano())
	removed, err := e.Service.PruneMessageStatsContext(ctx, now)
	if err != nil {
		slog.Warn("清理耗时统计失败", "err", err)
		return
	}
	if removed > 0 {
		slog.Info("已清理过期的处理耗时记录", "removed", removed)
	}
}
