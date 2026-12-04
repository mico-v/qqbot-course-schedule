package bot

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"sync"
	"time"

	"github.com/mico-v/qqbot-course-schedule/internal/render"
	"github.com/mico-v/qqbot-course-schedule/internal/schedule"
)

const (
	qqAvatarSize       = 100
	qqAvatarTTL        = 24 * time.Hour
	qqAvatarFailTTL    = 10 * time.Minute
	qqAvatarFetchLimit = 6
	qqAvatarBudget     = 250 * time.Millisecond
	qqAvatarCacheLimit = 1024
)

// qqAvatarURL builds the public QQ avatar URL; tests override it.
var qqAvatarURL = func(qq string) string {
	return fmt.Sprintf("https://q1.qlogo.cn/g?b=qq&nk=%s&s=%d", qq, qqAvatarSize)
}

type avatarCacheEntry struct {
	image   image.Image
	expires time.Time
}

// MemberAvatars resolves real avatars for members with a bound QQ number.
// Bindings and fetch failures are simply absent from the result, so the
// renderer falls back to the initial avatar.
func (e *Env) MemberAvatars(ctx context.Context, scopeID string, userIDs []string) map[string]image.Image {
	if e == nil || e.Service == nil || len(userIDs) == 0 {
		return nil
	}
	bindings, err := e.Service.MemberQQBindings(scopeID)
	if err != nil || len(bindings) == 0 {
		return nil
	}
	return e.memberAvatarsForBindings(ctx, bindings, userIDs)
}

func (e *Env) memberAvatarsForMembers(ctx context.Context, members map[string]*schedule.Member, userIDs []string) map[string]image.Image {
	if len(members) == 0 || len(userIDs) == 0 {
		return nil
	}
	bindings := make(map[string]string)
	for userID, member := range members {
		if member != nil && member.QQ != "" {
			bindings[userID] = member.QQ
		}
	}
	if len(bindings) == 0 {
		return nil
	}
	return e.memberAvatarsForBindings(ctx, bindings, userIDs)
}

type avatarFlight struct {
	done  chan struct{}
	image image.Image
}

func (e *Env) memberAvatarsForBindings(ctx context.Context, bindings map[string]string, userIDs []string) map[string]image.Image {
	qqForUser := make(map[string]string)
	var qqs []string
	seen := make(map[string]bool)
	for _, id := range userIDs {
		qq := bindings[id]
		if qq == "" {
			continue
		}
		qqForUser[id] = qq
		if !seen[qq] {
			seen[qq] = true
			qqs = append(qqs, qq)
		}
	}
	if len(qqs) == 0 {
		return nil
	}
	budget, cancel := context.WithTimeout(ctx, qqAvatarBudget)
	defer cancel()
	images := make(map[string]image.Image, len(qqs))
	for _, qq := range qqs {
		e.avatarMu.Lock()
		if cached := e.avatarCache[qq]; cached.image != nil {
			images[qq] = cached.image
		}
		e.avatarMu.Unlock()
	}
	jobs := make(chan string, len(qqs))
	for _, qq := range qqs {
		jobs <- qq
	}
	close(jobs)
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers := min(qqAvatarFetchLimit, len(qqs))
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for qq := range jobs {
				if budget.Err() != nil {
					return
				}
				if img := e.fetchQQAvatar(budget, qq); img != nil {
					mu.Lock()
					images[qq] = img
					mu.Unlock()
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-budget.Done():
	}
	result := make(map[string]image.Image, len(qqForUser))
	mu.Lock()
	for id, qq := range qqForUser {
		if img := images[qq]; img != nil {
			result[id] = img
		}
	}
	mu.Unlock()
	if len(result) == 0 {
		return nil
	}
	return result
}

func (e *Env) fetchQQAvatar(ctx context.Context, qq string) image.Image {
	if img, ok := e.avatarFromCache(qq); ok {
		return img
	}
	e.avatarMu.Lock()
	if flight := e.avatarFlights[qq]; flight != nil {
		e.avatarMu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-flight.done:
			return flight.image
		}
	}
	if e.avatarFlights == nil {
		e.avatarFlights = make(map[string]*avatarFlight)
	}
	if e.avatarSlots == nil {
		e.avatarSlots = make(chan struct{}, qqAvatarFetchLimit)
	}
	flight := &avatarFlight{done: make(chan struct{})}
	e.avatarFlights[qq] = flight
	slots := e.avatarSlots
	e.avatarMu.Unlock()
	defer func() {
		e.avatarMu.Lock()
		delete(e.avatarFlights, qq)
		close(flight.done)
		e.avatarMu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return nil
	case slots <- struct{}{}:
	}
	defer func() { <-slots }()
	if ctx.Err() != nil {
		return nil
	}
	path := filepath.Join(e.DataDir, "avatars", "qq", qq+".png")
	img := render.FetchImage(ctx, qqAvatarURL(qq), path, qqAvatarTTL)
	ttl := qqAvatarTTL
	if img == nil {
		ttl = qqAvatarFailTTL
		e.avatarMu.Lock()
		img = e.avatarCache[qq].image
		e.avatarMu.Unlock()
	}
	flight.image = img
	if ctx.Err() != nil {
		return img
	}
	e.rememberAvatar(qq, img, ttl)
	return img
}

func (e *Env) avatarFromCache(qq string) (image.Image, bool) {
	e.avatarMu.Lock()
	defer e.avatarMu.Unlock()
	entry, ok := e.avatarCache[qq]
	if !ok || time.Now().After(entry.expires) {
		return nil, false
	}
	return entry.image, true
}

func (e *Env) rememberAvatar(qq string, img image.Image, ttl time.Duration) {
	e.avatarMu.Lock()
	defer e.avatarMu.Unlock()
	if e.avatarCache == nil {
		e.avatarCache = make(map[string]avatarCacheEntry)
	}
	if _, exists := e.avatarCache[qq]; !exists && len(e.avatarCache) >= qqAvatarCacheLimit {
		now := time.Now()
		oldest := ""
		var earliest time.Time
		for key, entry := range e.avatarCache {
			if now.After(entry.expires) {
				delete(e.avatarCache, key)
				continue
			}
			if oldest == "" || entry.expires.Before(earliest) {
				oldest = key
				earliest = entry.expires
			}
		}
		if len(e.avatarCache) >= qqAvatarCacheLimit {
			delete(e.avatarCache, oldest)
		}
	}
	e.avatarCache[qq] = avatarCacheEntry{image: img, expires: time.Now().Add(ttl)}
}
