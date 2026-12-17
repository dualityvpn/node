// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package gateway

import (
	"net/http"
	"strings"

	"github.com/dualityvpn/node/internal/httpjson"
	"github.com/dualityvpn/node/internal/xray"
)

const (
	defaultInboundTag = "inbound"
	userStatPrefix    = "user"
	statSeparator     = ">>>"
	uplinkSuffix      = "uplink"
	downlinkSuffix    = "downlink"
)

// traffic is a pair of byte counters.
type traffic struct {
	Uplink   int64 `json:"uplink"`
	Downlink int64 `json:"downlink"`
}

type queryStatsResponse struct {
	Stats []xray.Stat `json:"stats"`
}

type combinedStatsResponse struct {
	Inbound traffic            `json:"inbound"`
	Users   map[string]traffic `json:"users"`
}

// queryStats handles GET /api/v1/stats/query?pattern=&reset=.
func (h *handler) queryStats(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	stats, err := h.xray.QueryStats(r.Context(), query.Get("pattern"), query.Get("reset") == "true")
	if err != nil {
		h.fail(w, r, "query stats", err)
		return
	}

	httpjson.Write(w, http.StatusOK, queryStatsResponse{Stats: stats})
}

// combinedStats handles GET /api/v1/stats/combined?inbound=&reset=. It returns the traffic of
// the inbound and the traffic of every user in one response.
func (h *handler) combinedStats(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	reset := query.Get("reset") == "true"
	inboundTag := query.Get("inbound")
	if inboundTag == "" {
		inboundTag = defaultInboundTag
	}

	inboundStats, err := h.xray.QueryStats(r.Context(), inboundTag, reset)
	if err != nil {
		h.fail(w, r, "query inbound stats", err)
		return
	}
	userStats, err := h.xray.QueryStats(r.Context(), userStatPrefix, reset)
	if err != nil {
		h.fail(w, r, "query user stats", err)
		return
	}

	httpjson.Write(w, http.StatusOK, combinedStatsResponse{
		Inbound: sumTraffic(inboundStats),
		Users:   trafficByUser(userStats),
	})
}

// sumTraffic adds up the uplink and downlink counters of stats.
func sumTraffic(stats []xray.Stat) traffic {
	var total traffic
	for _, stat := range stats {
		total.add(stat.Name, stat.Value)
	}
	return total
}

// trafficByUser groups counters named "user>>><id>>>>traffic>>>uplink" by user id.
func trafficByUser(stats []xray.Stat) map[string]traffic {
	users := make(map[string]traffic)
	for _, stat := range stats {
		parts := strings.Split(stat.Name, statSeparator)
		if len(parts) < 4 || parts[0] != userStatPrefix {
			continue
		}
		user := users[parts[1]]
		user.add(parts[3], stat.Value)
		users[parts[1]] = user
	}
	return users
}

func (t *traffic) add(direction string, bytes int64) {
	switch direction = strings.ToLower(direction); {
	case strings.HasSuffix(direction, uplinkSuffix):
		t.Uplink += bytes
	case strings.HasSuffix(direction, downlinkSuffix):
		t.Downlink += bytes
	}
}
