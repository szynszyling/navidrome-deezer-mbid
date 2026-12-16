package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

type lookupError struct {
	provider string
	reason   string
	delay    time.Duration
}

func (e *lookupError) Error() string {
	if e.delay <= 0 {
		return fmt.Sprintf("%s lookup failed (%s)", e.provider, e.reason)
	}
	seconds := max(int64(1), int64((e.delay+time.Second-1)/time.Second))
	return fmt.Sprintf("%s temporarily unavailable (%s): agent(retry_later:%d)", e.provider, e.reason, seconds)
}

func lookupOutcome(err error) string {
	if err == nil {
		return "ok"
	}
	var failure *lookupError
	if errors.As(err, &failure) {
		return failure.reason
	}
	return "failed"
}

func permanentFailure(err error) bool {
	var failure *lookupError
	return errors.As(err, &failure) && failure.delay <= 0
}

func (a *agent) forArtist(mbid, field string) *agent {
	call := *a
	call.mbid = normalizedMBID(mbid)
	call.field = field
	config := ""
	if a.config != nil && a.log != nil {
		config, _ = a.config("diagnostics")
	}
	call.diagnostics = strings.EqualFold(config, "true")
	return &call
}

func (a *agent) trace(format string, values ...any) {
	if a.diagnostics {
		a.log(fmt.Sprintf("deezer-mbid mbid=%q field=%s ", a.mbid, a.field) + fmt.Sprintf(format, values...))
	}
}

func (a *agent) cacheTrace(key, outcome string) {
	if a.diagnostics {
		parts := strings.SplitN(key, ":", 3)
		a.trace("cache=%s outcome=%s", strings.Join(parts[:min(len(parts), 2)], ":"), outcome)
	}
}
