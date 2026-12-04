package v1

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type SearchFilter string

const (
	FilterArtist   SearchFilter = "artist"
	FilterAlbum    SearchFilter = "album"
	FilterTime     SearchFilter = "time"
	FilterDuration SearchFilter = "duration"
	FilterVersion  SearchFilter = "version"
)

type TrackVersion string

const (
	VersionStudio       TrackVersion = "studio"
	VersionLive         TrackVersion = "live"
	VersionAcoustic     TrackVersion = "acoustic"
	VersionRemaster     TrackVersion = "remaster"
	VersionInstrumental TrackVersion = "instrumental"
)

func ValidTrackVersion(v string) bool {
	switch TrackVersion(v) {
	case VersionStudio, VersionLive, VersionAcoustic, VersionRemaster, VersionInstrumental:
		return true
	default:
		return false
	}
}

type TrackSort string

const (
	SortRelevance  TrackSort = "relevance"
	SortNewest     TrackSort = "newest"
	SortOldest     TrackSort = "oldest"
	SortPopularity TrackSort = "popularity"
)

func ValidTrackSort(s string) bool {
	switch TrackSort(s) {
	case SortRelevance, SortNewest, SortOldest, SortPopularity:
		return true
	default:
		return false
	}
}

// TimeRange represents a release date filter with year, month, or day precision.
// Either From or To may be empty for open-ended ranges (e.g. "2020.." or "..2019-12-31").
type TimeRange struct {
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

func ParseTimeRange(raw string) (TimeRange, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return TimeRange{}, fmt.Errorf("time filter must not be empty")
	}
	parts := strings.Split(raw, "..")
	if len(parts) > 2 {
		return TimeRange{}, fmt.Errorf("time filter must be DATE or FROM..TO")
	}
	if len(parts) == 1 {
		if _, _, err := parsePartialDateBounds(parts[0]); err != nil {
			return TimeRange{}, err
		}
		return TimeRange{From: parts[0], To: parts[0]}, nil
	}
	fromRaw := strings.TrimSpace(parts[0])
	toRaw := strings.TrimSpace(parts[1])
	if fromRaw == "" && toRaw == "" {
		return TimeRange{}, fmt.Errorf("time range must specify at least one bound")
	}
	var fromStart time.Time
	var toEnd time.Time
	var err error
	if fromRaw != "" {
		if fromStart, _, err = parsePartialDateBounds(fromRaw); err != nil {
			return TimeRange{}, err
		}
	}
	if toRaw != "" {
		if _, toEnd, err = parsePartialDateBounds(toRaw); err != nil {
			return TimeRange{}, err
		}
	}
	if fromRaw != "" && toRaw != "" && fromStart.After(toEnd) {
		return TimeRange{}, fmt.Errorf("time range start %q is after end %q", fromRaw, toRaw)
	}
	return TimeRange{From: fromRaw, To: toRaw}, nil
}

func parsePartialDateBounds(value string) (start, end time.Time, err error) {
	switch len(value) {
	case 4:
		t, parseErr := time.Parse("2006", value)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid date %q: expected YYYY, YYYY-MM, or YYYY-MM-DD", value)
		}
		return t, t.AddDate(1, 0, -1), nil
	case 7:
		t, parseErr := time.Parse("2006-01", value)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid date %q: expected YYYY, YYYY-MM, or YYYY-MM-DD", value)
		}
		return t, t.AddDate(0, 1, -1), nil
	case 10:
		t, parseErr := time.Parse("2006-01-02", value)
		if parseErr != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid date %q: expected YYYY, YYYY-MM, or YYYY-MM-DD", value)
		}
		return t, t, nil
	default:
		return time.Time{}, time.Time{}, fmt.Errorf("invalid date %q: expected YYYY, YYYY-MM, or YYYY-MM-DD", value)
	}
}

// DurationRange filters track duration in seconds (exact or min..max).
type DurationRange struct {
	MinSec *int `json:"min_sec,omitempty"`
	MaxSec *int `json:"max_sec,omitempty"`
}

func ParseDurationRange(raw string) (DurationRange, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DurationRange{}, fmt.Errorf("duration filter must not be empty")
	}
	parts := strings.Split(raw, "..")
	if len(parts) > 2 {
		return DurationRange{}, fmt.Errorf("duration filter must be SEC or MIN..MAX")
	}
	parsePositive := func(s string) (int, error) {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("duration %q must be a positive integer (seconds)", s)
		}
		return n, nil
	}
	if len(parts) == 1 {
		n, err := parsePositive(parts[0])
		if err != nil {
			return DurationRange{}, err
		}
		return DurationRange{MinSec: &n, MaxSec: &n}, nil
	}
	minRaw := strings.TrimSpace(parts[0])
	maxRaw := strings.TrimSpace(parts[1])
	if minRaw == "" && maxRaw == "" {
		return DurationRange{}, fmt.Errorf("duration range must specify at least one bound")
	}
	var out DurationRange
	if minRaw != "" {
		n, err := parsePositive(minRaw)
		if err != nil {
			return DurationRange{}, err
		}
		out.MinSec = &n
	}
	if maxRaw != "" {
		n, err := parsePositive(maxRaw)
		if err != nil {
			return DurationRange{}, err
		}
		out.MaxSec = &n
	}
	if out.MinSec != nil && out.MaxSec != nil && *out.MinSec > *out.MaxSec {
		return DurationRange{}, fmt.Errorf("duration min %d exceeds max %d", *out.MinSec, *out.MaxSec)
	}
	return out, nil
}

// TrackSearchQuery carries structured search parameters for platform.track.search.
type TrackSearchQuery struct {
	Query    string         `json:"query,omitempty"`
	Artist   string         `json:"artist,omitempty"`
	Album    string         `json:"album,omitempty"`
	Time     *TimeRange     `json:"time,omitempty"`
	Duration *DurationRange `json:"duration,omitempty"`
	Version  TrackVersion   `json:"version,omitempty"`
	Sort     TrackSort      `json:"sort,omitempty"`
}

// SearchCapabilities declares which structured filters and sorts a platform supports.
type SearchCapabilities struct {
	Filters []SearchFilter `json:"filters"`
	Sorts   []TrackSort    `json:"sorts"`
}
