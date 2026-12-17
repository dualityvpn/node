// SPDX-License-Identifier: GPL-3.0-only
// Copyright (C) 2026 Duality VPN

// Package httpjson writes the JSON answers of the node's HTTP APIs.
package httpjson

import (
	"encoding/json"
	"net/http"
)

// ErrorBody is the body of every error response.
type ErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Write answers with status and body encoded as JSON.
func Write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// Error answers with status and an ErrorBody carrying message.
func Error(w http.ResponseWriter, status int, message string) {
	Write(w, status, ErrorBody{Code: status, Message: message})
}
