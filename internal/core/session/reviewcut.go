package session

import (
	"sort"
	"strconv"
	"time"
)

type ReviewsLost struct {
	Blocks  int
	Since   time.Time
	Unknown bool
}

func (l ReviewsLost) Item() string {
	const of = "review records that keep every block nobody overrode: "
	const holds = "; it can't tell which commits they held, so it holds every push that needs a review, and only the person's Allow with a reason pushes one"
	switch {
	case l.Unknown:
		return of + "the engine couldn't read whether its review records (reviews.json) dropped such a block" + holds
	case l.Blocks <= 0:
		return ""
	}
	n := "1 of them"
	if l.Blocks > 1 {
		n = strconv.Itoa(l.Blocks) + " of them"
	}
	return of + "the engine's review records (reviews.json) reached the 4 MiB it reads with nothing left to drop but such blocks, so it dropped " + n + ", the first on " + l.Since.UTC().Format(time.DateOnly) + holds
}

func CutReviews(list []ReviewEntry, fits func([]ReviewEntry) bool) ([]ReviewEntry, int) {
	if fits(list) {
		return list, 0
	}
	list, _ = cutOldest(list, func(ReviewEntry) bool { return true }, func(e ReviewEntry) (ReviewEntry, bool) { return heldBlock(e), blockStays(e) }, fits)
	return cutOldest(list, blockStays, func(e ReviewEntry) (ReviewEntry, bool) { return e, false }, fits)
}

func cutOldest(list []ReviewEntry, which func(ReviewEntry) bool, shed func(ReviewEntry) (ReviewEntry, bool), fits func([]ReviewEntry) bool) ([]ReviewEntry, int) {
	var at []int
	for i, e := range list {
		if which(e) {
			at = append(at, i)
		}
	}
	cut := func(n int) ([]ReviewEntry, int) {
		out := make([]ReviewEntry, 0, len(list))
		k, dropped := 0, 0
		for i, e := range list {
			if k < n && at[k] == i {
				k++
				var kept bool
				if e, kept = shed(e); !kept {
					dropped++
					continue
				}
			}
			out = append(out, e)
		}
		return out, dropped
	}
	n := sort.Search(len(at), func(n int) bool { l, _ := cut(n); return fits(l) })
	return cut(n)
}
