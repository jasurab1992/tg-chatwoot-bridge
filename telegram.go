package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"math/rand"
	"os"
	"strings"
	"sync"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/downloader"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"golang.org/x/term"
)

// TelegramBridge manages the Telegram client and bridges messages to Chatwoot.
type TelegramBridge struct {
	cfg Config
	db  *DB
	cw  *ChatwootClient

	mu  sync.RWMutex
	api *tg.Client
}

func NewTelegramBridge(cfg Config, db *DB, cw *ChatwootClient) *TelegramBridge {
	return &TelegramBridge{cfg: cfg, db: db, cw: cw}
}

func (b *TelegramBridge) setAPI(api *tg.Client) {
	b.mu.Lock()
	b.api = api
	b.mu.Unlock()
}

func (b *TelegramBridge) getAPI() *tg.Client {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.api
}

// Run starts the Telegram client and blocks until ctx is cancelled.
func (b *TelegramBridge) Run(ctx context.Context) error {
	client := telegram.NewClient(b.cfg.Telegram.APIID, b.cfg.Telegram.APIHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: b.cfg.Telegram.Session},
	})

	return client.Run(ctx, func(ctx context.Context) error {
		flow := auth.NewFlow(termAuth{phone: b.cfg.Telegram.Phone}, auth.SendCodeOptions{})
		if err := client.Auth().IfNecessary(ctx, flow); err != nil {
			return fmt.Errorf("auth: %w", err)
		}

		self, err := client.Self(ctx)
		if err != nil {
			return fmt.Errorf("get self: %w", err)
		}
		log.Printf("Telegram: signed in as %s (id=%d)", self.Username, self.ID)

		api := client.API()
		b.setAPI(api)

		dispatcher := tg.NewUpdateDispatcher()
		dispatcher.OnNewMessage(b.handleNewMessage(api))

		updManager := updates.New(updates.Config{Handler: dispatcher})
		return updManager.Run(ctx, api, self.ID, updates.AuthOptions{
			OnStart: func(ctx context.Context) {
				log.Println("Telegram: listening for messages")
			},
		})
	})
}

func (b *TelegramBridge) handleNewMessage(api *tg.Client) tg.NewMessageHandler {
	return func(ctx context.Context, e tg.Entities, update *tg.UpdateNewMessage) error {
		msg, ok := update.Message.(*tg.Message)
		if !ok || msg.Out {
			return nil
		}

		peerUser, ok := msg.PeerID.(*tg.PeerUser)
		if !ok {
			return nil // группы и каналы игнорируем
		}

		tgUser, ok := e.Users[peerUser.UserID]
		if !ok || tgUser == nil {
			return nil
		}

		convID, exists := b.db.GetConvID(tgUser.ID)
		if !exists {
			contactID, err := b.cw.GetOrCreateContact(tgUser.ID, tgUser.FirstName, tgUser.LastName, tgUser.Username)
			if err != nil {
				return fmt.Errorf("get/create contact: %w", err)
			}
			convID, err = b.cw.CreateConversation(contactID, tgUser.ID)
			if err != nil {
				return fmt.Errorf("create conversation: %w", err)
			}
			if err := b.db.SaveMapping(tgUser.ID, tgUser.AccessHash, convID); err != nil {
				return fmt.Errorf("save mapping: %w", err)
			}
			log.Printf("New conversation cw=%d for tg_user=%d", convID, tgUser.ID)
		}

		if msg.Media != nil {
			return b.handleMedia(ctx, api, msg, convID)
		}

		if msg.Message != "" {
			if err := b.cw.SendText(convID, msg.Message); err != nil {
				return fmt.Errorf("send text: %w", err)
			}
			log.Printf("Text → Chatwoot conv=%d", convID)
		}
		return nil
	}
}

func (b *TelegramBridge) handleMedia(ctx context.Context, api *tg.Client, msg *tg.Message, convID int64) error {
	dl := downloader.NewDownloader()

	switch media := msg.Media.(type) {
	case *tg.MessageMediaPhoto:
		photo, ok := media.Photo.(*tg.Photo)
		if !ok {
			break
		}
		var bestSize *tg.PhotoSize
		for _, s := range photo.Sizes {
			if ps, ok := s.(*tg.PhotoSize); ok {
				bestSize = ps
			}
		}
		if bestSize == nil {
			break
		}
		buf := &bytes.Buffer{}
		if _, err := dl.Download(api, &tg.InputPhotoFileLocation{
			ID:            photo.ID,
			AccessHash:    photo.AccessHash,
			FileReference: photo.FileReference,
			ThumbSize:     bestSize.Type,
		}).Stream(ctx, buf); err != nil {
			return fmt.Errorf("download photo: %w", err)
		}
		if err := b.cw.SendAttachment(convID, "photo.jpg", "image/jpeg", buf.Bytes(), msg.Message); err != nil {
			return fmt.Errorf("send photo: %w", err)
		}
		log.Printf("Photo → Chatwoot conv=%d", convID)

	case *tg.MessageMediaDocument:
		doc, ok := media.Document.(*tg.Document)
		if !ok {
			break
		}
		filename := "file"
		for _, attr := range doc.Attributes {
			if fn, ok := attr.(*tg.DocumentAttributeFilename); ok {
				filename = fn.FileName
				break
			}
		}
		buf := &bytes.Buffer{}
		if _, err := dl.Download(api, &tg.InputDocumentFileLocation{
			ID:            doc.ID,
			AccessHash:    doc.AccessHash,
			FileReference: doc.FileReference,
		}).Stream(ctx, buf); err != nil {
			return fmt.Errorf("download document: %w", err)
		}
		mime := doc.MimeType
		if mime == "" {
			mime = "application/octet-stream"
		}
		if err := b.cw.SendAttachment(convID, filename, mime, buf.Bytes(), msg.Message); err != nil {
			return fmt.Errorf("send document: %w", err)
		}
		log.Printf("Document '%s' → Chatwoot conv=%d", filename, convID)

	default:
		text := msg.Message
		if text == "" {
			text = fmt.Sprintf("[%T]", media)
		}
		_ = b.cw.SendText(convID, text)
	}
	return nil
}

// SendMessage sends a text message to a Telegram user by Chatwoot conversation ID.
func (b *TelegramBridge) SendMessage(ctx context.Context, cwConvID int64, text string) error {
	api := b.getAPI()
	if api == nil {
		return fmt.Errorf("telegram client not ready")
	}
	userID, accessHash, ok := b.db.GetTGUser(cwConvID)
	if !ok {
		return fmt.Errorf("no telegram user for cw_conv=%d", cwConvID)
	}
	_, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     &tg.InputPeerUser{UserID: userID, AccessHash: accessHash},
		Message:  text,
		RandomID: rand.Int63(),
	})
	return err
}

// SendFile uploads bytes and sends as a file to Telegram user.
func (b *TelegramBridge) SendFile(ctx context.Context, cwConvID int64, fileData []byte, filename string) error {
	api := b.getAPI()
	if api == nil {
		return fmt.Errorf("telegram client not ready")
	}
	userID, accessHash, ok := b.db.GetTGUser(cwConvID)
	if !ok {
		return fmt.Errorf("no telegram user for cw_conv=%d", cwConvID)
	}

	up := uploader.NewUploader(api)
	uploaded, err := up.FromBytes(ctx, filename, fileData)
	if err != nil {
		return fmt.Errorf("upload file: %w", err)
	}

	_, err = api.MessagesSendMedia(ctx, &tg.MessagesSendMediaRequest{
		Peer: &tg.InputPeerUser{UserID: userID, AccessHash: accessHash},
		Media: &tg.InputMediaUploadedDocument{
			File:     uploaded,
			MimeType: "application/octet-stream",
			Attributes: []tg.DocumentAttributeClass{
				&tg.DocumentAttributeFilename{FileName: filename},
			},
		},
		RandomID: rand.Int63(),
	})
	return err
}

// ── Auth flow (interactive terminal) ─────────────────────────────────────────

type termAuth struct {
	phone string
}

func (a termAuth) Phone(_ context.Context) (string, error) {
	return a.phone, nil
}

func (a termAuth) Password(_ context.Context) (string, error) {
	fmt.Print("Enter 2FA password: ")
	p, err := term.ReadPassword(0)
	fmt.Println()
	return string(p), err
}

func (a termAuth) Code(_ context.Context, _ *tg.AuthSentCode) (string, error) {
	fmt.Print("Enter the code you received: ")
	r := bufio.NewReader(os.Stdin)
	code, err := r.ReadString('\n')
	return strings.TrimSpace(code), err
}

func (a termAuth) AcceptTermsOfService(_ context.Context, tos tg.HelpTermsOfService) error {
	return &auth.SignUpRequired{TermsOfService: tos}
}

func (a termAuth) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, fmt.Errorf("sign up not supported — use an existing account")
}
