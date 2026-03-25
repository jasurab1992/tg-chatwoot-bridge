package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
)

type ChatwootClient struct {
	cfg    Config
	client *http.Client
}

func NewChatwootClient(cfg Config) *ChatwootClient {
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: cfg.Chatwoot.SkipTLSVerify},
	}
	c := &ChatwootClient{
		cfg: cfg,
		client: &http.Client{
			Transport: transport,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				req.Header.Set("api_access_token", cfg.Chatwoot.AccessToken)
				if cfg.Chatwoot.HostHeader != "" {
					req.Header.Set("Host", cfg.Chatwoot.HostHeader)
				}
				return nil
			},
		},
	}
	return c
}

func (c *ChatwootClient) baseURL() string {
	return fmt.Sprintf("%s/api/v1/accounts/%s", c.cfg.Chatwoot.URL, c.cfg.Chatwoot.AccountID)
}

func (c *ChatwootClient) newRequest(method, url string, body io.Reader, contentType string) (*http.Request, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("api_access_token", c.cfg.Chatwoot.AccessToken)
	if c.cfg.Chatwoot.HostHeader != "" {
		req.Header.Set("Host", c.cfg.Chatwoot.HostHeader)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

func (c *ChatwootClient) doJSON(method, path string, payload interface{}) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(method, c.baseURL()+path, bytes.NewReader(b), "application/json")
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("chatwoot %s %s: %s", method, path, resp.Status)
	}
	return data, nil
}

// GetOrCreateContact finds contact by TG user ID or creates one.
func (c *ChatwootClient) GetOrCreateContact(tgUserID int64, firstName, lastName, username string) (int64, error) {
	identifier := fmt.Sprintf("%d", tgUserID)

	// Search
	req, err := c.newRequest("GET",
		fmt.Sprintf("%s/contacts/search?q=%s&include_contacts=true", c.baseURL(), identifier),
		nil, "")
	if err != nil {
		return 0, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	var searchResult struct {
		Payload []struct {
			ID         int64  `json:"id"`
			Identifier string `json:"identifier"`
		} `json:"payload"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&searchResult); err == nil {
		for _, contact := range searchResult.Payload {
			if contact.Identifier == identifier {
				return contact.ID, nil
			}
		}
	}

	// Create
	name := strings.TrimSpace(firstName + " " + lastName)
	if name == "" {
		name = identifier
	}
	payload := map[string]interface{}{
		"inbox_id":   c.cfg.Chatwoot.InboxID,
		"name":       name,
		"identifier": identifier,
	}
	if username != "" {
		payload["additional_attributes"] = map[string]string{"username": "@" + username}
	}

	data, err := c.doJSON("POST", "/contacts", payload)
	if err != nil {
		return 0, fmt.Errorf("create contact: %w", err)
	}

	var result struct {
		Payload struct {
			Contact struct {
				ID int64 `json:"id"`
			} `json:"contact"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return 0, fmt.Errorf("parse contact response: %w", err)
	}
	return result.Payload.Contact.ID, nil
}

// CreateConversation opens a new conversation in Chatwoot.
func (c *ChatwootClient) CreateConversation(contactID, tgUserID int64) (int64, error) {
	payload := map[string]interface{}{
		"source_id":  fmt.Sprintf("%d", tgUserID),
		"inbox_id":   c.cfg.Chatwoot.InboxID,
		"contact_id": contactID,
		"status":     "open",
	}
	data, err := c.doJSON("POST", "/conversations", payload)
	if err != nil {
		return 0, fmt.Errorf("create conversation: %w", err)
	}
	var result struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return 0, fmt.Errorf("parse conversation response: %w", err)
	}
	return result.ID, nil
}

// SendText sends a plain text message to a Chatwoot conversation.
func (c *ChatwootClient) SendText(convID int64, text string) error {
	payload := map[string]interface{}{
		"content":      text,
		"message_type": "incoming",
		"private":      false,
	}
	_, err := c.doJSON("POST", fmt.Sprintf("/conversations/%d/messages", convID), payload)
	return err
}

// SendAttachment uploads a file attachment to a Chatwoot conversation.
func (c *ChatwootClient) SendAttachment(convID int64, filename, mimeType string, fileData []byte, caption string) error {
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)

	_ = w.WriteField("message_type", "incoming")
	_ = w.WriteField("private", "false")
	if caption != "" {
		_ = w.WriteField("content", caption)
	}

	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="attachments[]"; filename="%s"`, filename))
	h.Set("Content-Type", mimeType)
	part, _ := w.CreatePart(h)
	_, _ = part.Write(fileData)
	w.Close()

	req, err := c.newRequest("POST",
		fmt.Sprintf("%s/conversations/%d/messages", c.baseURL(), convID),
		body, w.FormDataContentType())
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("send attachment: %s — %s", resp.Status, b)
	}
	return nil
}
