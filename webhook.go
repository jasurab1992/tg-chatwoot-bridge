package main

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
)

type webhookPayload struct {
	Event       string `json:"event"`
	MessageType string `json:"message_type"`
	Content     string `json:"content"`
	Conversation struct {
		ID int64 `json:"id"`
	} `json:"conversation"`
	Attachments []struct {
		DataURL string `json:"data_url"`
	} `json:"attachments"`
}

func webhookHandler(bridge *TelegramBridge) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))

		var payload webhookPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return
		}

		if payload.Event != "message_created" || payload.MessageType != "outgoing" {
			return
		}

		convID := payload.Conversation.ID
		if convID == 0 {
			return
		}

		text := strings.ReplaceAll(payload.Content, "\\\n", "\n")
		text = strings.ReplaceAll(text, "\\n", "\n")

		if text != "" {
			if err := bridge.SendMessage(r.Context(), convID, text); err != nil {
				log.Printf("Send text to TG conv=%d: %v", convID, err)
			} else {
				log.Printf("Text → TG conv=%d", convID)
			}
		}

		for _, att := range payload.Attachments {
			if att.DataURL == "" {
				continue
			}
			data, name, err := downloadURL(att.DataURL)
			if err != nil {
				log.Printf("Download attachment %s: %v", att.DataURL, err)
				continue
			}
			if err := bridge.SendFile(r.Context(), convID, data, name); err != nil {
				log.Printf("Send file to TG conv=%d: %v", convID, err)
			} else {
				log.Printf("File '%s' → TG conv=%d", name, convID)
			}
		}
	}
}

func downloadURL(rawURL string) ([]byte, string, error) {
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	// Extract filename from URL
	parts := strings.Split(strings.Split(rawURL, "?")[0], "/")
	name := parts[len(parts)-1]
	if name == "" {
		name = "file"
	}
	return data, name, nil
}
