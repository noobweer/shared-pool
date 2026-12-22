package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const defaultTelegramAPI = "https://api.telegram.org"

var validTelegramFilePath = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)

// newTelegramHTTPClients builds dedicated HTTP clients with a tuned keep-alive pool:
// pollClient handles 25s long-polling; apiClient handles fast concurrent sends/edits/deletes;
// mediaClient handles file downloads separately without tying up the poller.
func newTelegramHTTPClients() (pollClient, apiClient, mediaClient *http.Client) {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{Transport: transport, Timeout: 40 * time.Second},
		&http.Client{Transport: transport, Timeout: 12 * time.Second},
		&http.Client{Transport: transport, Timeout: 25 * time.Second}
}

func (b *Bot) postJSON(ctx context.Context, method string, payload any) (bool, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	endpoint := fmt.Sprintf("%s/bot%s/%s", b.apiBase, b.token, method)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return false, errors.New(b.sanitizeErr(err))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.apiClient.Do(req)
	if err != nil {
		return false, errors.New(b.sanitizeErr(err))
	}
	defer resp.Body.Close()

	var apiResp struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32*1024)).Decode(&apiResp); err != nil {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return true, nil
		}
		return false, fmt.Errorf("telegram %s http %d (non-JSON response)", method, resp.StatusCode)
	}
	if !apiResp.OK {
		return false, fmt.Errorf("telegram %s error %d: %s", method, apiResp.ErrorCode, apiResp.Description)
	}
	return true, nil
}

func (b *Bot) registerCommands(ctx context.Context) {
	cmds := []tgBotCommand{
		{Command: "spaces", Description: "List spaces and @slug shortcuts"},
		{Command: "link", Description: "Connect account (/link sp_live_...)"},
		{Command: "unlink", Description: "Disconnect Telegram account"},
	}
	if _, err := b.postJSON(ctx, "setMyCommands", map[string]any{
		"commands": cmds,
		"scope":    map[string]string{"type": "all_private_chats"},
	}); err != nil {
		slog.Warn("telegram setMyCommands failed", "err", b.sanitizeErr(err))
	}
	if _, err := b.postJSON(ctx, "setChatMenuButton", map[string]any{
		"menu_button": map[string]string{"type": "commands"},
	}); err != nil {
		slog.Warn("telegram setChatMenuButton failed", "err", b.sanitizeErr(err))
	}
}

func (b *Bot) getUpdates(ctx context.Context, offset int64) ([]tgUpdate, int, error) {
	allowed := url.QueryEscape(`["message","callback_query"]`)
	endpoint := fmt.Sprintf("%s/bot%s/getUpdates?timeout=25&offset=%d&allowed_updates=%s", b.apiBase, b.token, offset, allowed)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, 0, errors.New(b.sanitizeErr(err))
	}
	resp, err := b.pollClient.Do(req)
	if err != nil {
		return nil, 0, errors.New(b.sanitizeErr(err))
	}
	defer resp.Body.Close()

	var payload struct {
		OK          bool       `json:"ok"`
		ErrorCode   int        `json:"error_code"`
		Description string     `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
		Result []tgUpdate `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, 0, fmt.Errorf("status %d decode failed: %s", resp.StatusCode, b.sanitizeErr(err))
	}
	if !payload.OK {
		return nil, payload.Parameters.RetryAfter, fmt.Errorf("telegram api error %d: %s", payload.ErrorCode, payload.Description)
	}
	return payload.Result, 0, nil
}

func (b *Bot) sendHTML(ctx context.Context, chatID, replyToMsgID int64, htmlText string, markup *tgInlineKeyboard) {
	payload := map[string]any{
		"chat_id":              chatID,
		"text":                 htmlText,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if replyToMsgID > 0 {
		payload["reply_parameters"] = map[string]any{
			"message_id":                replyToMsgID,
			"allow_sending_without_reply": true,
		}
	}
	if markup != nil && len(markup.InlineKeyboard) > 0 {
		payload["reply_markup"] = markup
	}
	if _, err := b.postJSON(ctx, "sendMessage", payload); err != nil {
		slog.Warn("telegram sendMessage failed", "err", b.sanitizeErr(err))
	}
}

func (b *Bot) editHTML(ctx context.Context, chatID, msgID int64, htmlText string, markup *tgInlineKeyboard) {
	payload := map[string]any{
		"chat_id":              chatID,
		"message_id":           msgID,
		"text":                 htmlText,
		"parse_mode":           "HTML",
		"link_preview_options": map[string]bool{"is_disabled": true},
	}
	if markup != nil {
		payload["reply_markup"] = markup
	} else {
		payload["reply_markup"] = tgInlineKeyboard{InlineKeyboard: [][]tgInlineButton{}}
	}
	if _, err := b.postJSON(ctx, "editMessageText", payload); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
			slog.Warn("telegram editMessageText failed", "err", b.sanitizeErr(err))
		}
	}
}

func (b *Bot) deleteMessage(ctx context.Context, chatID, msgID int64) bool {
	if msgID <= 0 {
		return false
	}
	ok, err := b.postJSON(ctx, "deleteMessage", map[string]any{
		"chat_id":    chatID,
		"message_id": msgID,
	})
	if err != nil {
		slog.Warn("telegram deleteMessage failed", "err", b.sanitizeErr(err))
		return false
	}
	return ok
}

func (b *Bot) answerCallback(ctx context.Context, callbackID, text string) {
	payload := map[string]any{
		"callback_query_id": callbackID,
	}
	if text != "" {
		payload["text"] = truncateRunes(text, 180)
	}
	if _, err := b.postJSON(ctx, "answerCallbackQuery", payload); err != nil {
		slog.Warn("telegram answerCallbackQuery failed", "err", b.sanitizeErr(err))
	}
}

func (b *Bot) downloadTelegramFile(ctx context.Context, fileID string) (io.ReadCloser, error) {
	infoURL := fmt.Sprintf("%s/bot%s/getFile?file_id=%s", b.apiBase, b.token, url.QueryEscape(fileID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, infoURL, nil)
	if err != nil {
		return nil, errors.New(b.sanitizeErr(err))
	}
	resp, err := b.apiClient.Do(req)
	if err != nil {
		return nil, errors.New(b.sanitizeErr(err))
	}
	defer resp.Body.Close()

	var info struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
		Result      struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil {
		return nil, fmt.Errorf("telegram getFile http %d decode failed", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !info.OK || info.Result.FilePath == "" {
		if info.Description != "" {
			return nil, fmt.Errorf("telegram getFile error %d: %s", info.ErrorCode, info.Description)
		}
		return nil, fmt.Errorf("telegram getFile failed (status %d)", resp.StatusCode)
	}
	fp := info.Result.FilePath
	if strings.HasPrefix(fp, "/") || strings.Contains(fp, "..") || !validTelegramFilePath.MatchString(fp) {
		return nil, errors.New("telegram getFile returned invalid file_path")
	}

	dlURL := fmt.Sprintf("%s/file/bot%s/%s", b.apiBase, b.token, fp)
	dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, errors.New(b.sanitizeErr(err))
	}
	client := b.mediaClient
	if client == nil {
		client = b.apiClient
	}
	dlResp, err := client.Do(dlReq)
	if err != nil {
		return nil, errors.New(b.sanitizeErr(err))
	}
	if dlResp.StatusCode < 200 || dlResp.StatusCode >= 300 {
		dlResp.Body.Close()
		return nil, fmt.Errorf("file download status %d", dlResp.StatusCode)
	}
	return dlResp.Body, nil
}
