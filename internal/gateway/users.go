// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/dualityvpn/node/internal/httpjson"
	"github.com/dualityvpn/node/internal/xray"
)

const (
	maxBodyBytes      = 16 << 10
	maxPasswordLength = 256
)

// A user id and an inbound tag are short names; the backend sends a UUID as the id.
var namePattern = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,128}$`)

// userRequest is the body of the requests that add and remove a user. The identifier is sent
// as "email", the name Xray gives to it.
type userRequest struct {
	InboundTag string `json:"inboundTag"`
	ID         string `json:"email"`
	Password   string `json:"password"`
}

// decodeUserRequest reads a request body of limited size and checks the id and the tag.
func decodeUserRequest(w http.ResponseWriter, r *http.Request) (userRequest, bool) {
	var request userRequest
	body := http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(body).Decode(&request); err != nil {
		httpjson.Error(w, http.StatusBadRequest, "invalid request body")
		return request, false
	}
	if !namePattern.MatchString(request.ID) || !namePattern.MatchString(request.InboundTag) {
		httpjson.Error(w, http.StatusBadRequest, "invalid email or inboundTag")
		return request, false
	}
	return request, true
}

// addUser handles POST /api/v1/users/. The user is written to the configuration file and then
// added to the running Xray. If Xray refuses, the file is put back, so the two never disagree.
func (h *handler) addUser(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeUserRequest(w, r)
	if !ok {
		return
	}
	if request.Password == "" || len(request.Password) > maxPasswordLength {
		httpjson.Error(w, http.StatusBadRequest, "invalid password")
		return
	}

	err := h.clients.Add(xray.Client{ID: request.ID, Password: request.Password})
	if errors.Is(err, xray.ErrClientExists) {
		httpjson.Error(w, http.StatusBadRequest, "the user already exists")
		return
	}
	if err != nil {
		h.fail(w, r, "store the user", err)
		return
	}

	err = h.xray.AddUser(r.Context(), request.InboundTag, request.ID, request.Password)
	if err != nil && !xray.IsUserExists(err) {
		if _, undoErr := h.clients.Remove(request.ID); undoErr != nil {
			h.logger.ErrorContext(r.Context(), "undo of a stored user failed", "error", undoErr)
		}
		h.fail(w, r, "add the user to xray", err)
		return
	}

	httpjson.Write(w, http.StatusCreated, nil)
}

// removeUser handles DELETE /api/v1/users/. A user the node does not know gives 404. If Xray
// fails to drop the user, the file gets the user back and the caller may retry.
func (h *handler) removeUser(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeUserRequest(w, r)
	if !ok {
		return
	}

	removed, err := h.clients.Remove(request.ID)
	if errors.Is(err, xray.ErrClientNotFound) {
		httpjson.Error(w, http.StatusNotFound, "the user does not exist")
		return
	}
	if err != nil {
		h.fail(w, r, "remove the stored user", err)
		return
	}

	err = h.xray.RemoveUser(r.Context(), request.InboundTag, request.ID)
	if err != nil && !xray.IsUserNotFound(err) {
		if undoErr := h.clients.Add(removed); undoErr != nil {
			h.logger.ErrorContext(r.Context(), "undo of a removed user failed", "error", undoErr)
		}
		h.fail(w, r, "remove the user from xray", err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
