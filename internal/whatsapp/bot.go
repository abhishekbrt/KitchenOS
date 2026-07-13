package whatsapp

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	"kitchenos/internal/agent"
)

const (
	defaultImageMIMEType = "image/jpeg"
	maxImageBytes        = 10 * 1024 * 1024
	imageTooLargeReply   = "That image is too large for me to analyze. Please send an image under 10 MB."
	imageDownloadReply   = "I couldn't download that image. Please try sending it again."
)

// Responder runs the agent for an accepted WhatsApp input message.
type Responder interface {
	Run(ctx context.Context, req agent.RunRequest) (agent.RunResponse, error)
}

// CommandHandler handles deterministic user commands before agent execution.
type CommandHandler interface {
	Handle(ctx context.Context, sessionID, inputID, text string) (handled bool, reply string, err error)
}

// DeliveryTracker records successful delivery of a completed agent reply.
type DeliveryTracker interface {
	MarkDelivered(ctx context.Context, sessionID, inputID string) error
}

// Run connects the WhatsApp client and handles allowlisted private messages until ctx is canceled.
func Run(ctx context.Context, client *whatsmeow.Client, responder Responder, commands CommandHandler, deliveries DeliveryTracker, allowed *AllowedPhones, out io.Writer, logger *slog.Logger) error {
	if client == nil {
		return fmt.Errorf("whatsapp client is required")
	}
	if responder == nil {
		return fmt.Errorf("responder is required")
	}
	if allowed == nil {
		return fmt.Errorf("allowed phones are required")
	}
	if out == nil {
		out = io.Discard
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	if client.Store.ID == nil {
		qrChan, err := client.GetQRChannel(ctx)
		if err != nil {
			return fmt.Errorf("get QR channel: %w", err)
		}
		go printQREvents(qrChan, out, logger)
	}

	sentMessages := newSentMessageCache()
	client.AddEventHandler(func(evt any) {
		message, ok := evt.(*events.Message)
		if !ok {
			return
		}
		logger.Debug("whatsapp.message.received", whatsappMessageAttrs(message)...)
		input, ok, reason, err := ExtractPrivateInputWithReason(ctx, message, allowed, lidResolver(client), selfJIDs(client), sentMessages.Contains)
		if err != nil {
			attrs := append(whatsappMessageAttrs(message), "reason", string(reason), "error", err)
			logger.Warn("whatsapp.message.ignored", attrs...)
			return
		}
		if !ok {
			attrs := append(whatsappMessageAttrs(message), "reason", string(reason))
			logger.Debug("whatsapp.message.ignored", attrs...)
			return
		}
		if commands != nil {
			handled, reply, err := commands.Handle(ctx, input.SessionID, string(message.Info.ID), input.Text)
			if err != nil {
				logger.Warn("whatsapp.command.failed", "message_id", string(message.Info.ID), "error", err)
				return
			}
			if handled {
				if reply != "" {
					sendReply(ctx, client, logger, sentMessages, message.Info.Chat, agent.NewRunID(), reply)
				}
				return
			}
		}
		go handleMessage(ctx, client, responder, deliveries, logger, sentMessages, message, input)
	})

	if err := client.Connect(); err != nil {
		return fmt.Errorf("connect whatsapp: %w", err)
	}
	logger.Info("app.ready", "transport", "whatsapp")

	<-ctx.Done()
	client.Disconnect()
	logger.Info("app.shutdown", "transport", "whatsapp", "reason", ctx.Err())
	return nil
}

func handleMessage(ctx context.Context, client *whatsmeow.Client, responder Responder, deliveries DeliveryTracker, logger *slog.Logger, sentMessages *sentMessageCache, message *events.Message, input Input) {
	startedAt := time.Now()
	runID := agent.NewRunID()
	acceptedAttrs := append(whatsappMessageAttrs(message),
		"run_id", runID,
		"user_phone", input.Phone,
		"session_id", input.SessionID,
		"input_chars", len(input.Text),
		"has_image", input.Image != nil,
	)
	if input.Image != nil {
		acceptedAttrs = append(acceptedAttrs,
			"image_declared_bytes", input.Image.GetFileLength(),
			"image_mime_type", imageMIMEType(input.Image),
		)
	}
	logger.Info("whatsapp.message.accepted", acceptedAttrs...)

	agentMessage := agent.Message{
		Role:    agent.RoleUser,
		Content: input.Text,
	}
	if input.Image != nil {
		if input.Image.GetFileLength() > maxImageBytes {
			logger.Warn("whatsapp.image.too_large",
				"run_id", runID,
				"chat_jid", message.Info.Chat.String(),
				"message_id", string(message.Info.ID),
				"declared_bytes", input.Image.GetFileLength(),
				"max_bytes", maxImageBytes,
			)
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, runID, imageTooLargeReply)
			return
		}
		data, err := client.Download(ctx, input.Image)
		if err != nil {
			logger.Warn("whatsapp.image.download_failed",
				"run_id", runID,
				"chat_jid", message.Info.Chat.String(),
				"message_id", string(message.Info.ID),
				"declared_bytes", input.Image.GetFileLength(),
				"mime_type", imageMIMEType(input.Image),
				"error", err,
			)
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, runID, imageDownloadReply)
			return
		}
		if len(data) > maxImageBytes {
			logger.Warn("whatsapp.image.too_large",
				"run_id", runID,
				"chat_jid", message.Info.Chat.String(),
				"message_id", string(message.Info.ID),
				"downloaded_bytes", len(data),
				"max_bytes", maxImageBytes,
			)
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, runID, imageTooLargeReply)
			return
		}
		agentMessage.Attachments = []agent.Attachment{{
			Kind:     agent.AttachmentKindImage,
			MIMEType: imageMIMEType(input.Image),
			Data:     data,
		}}
	}

	resp, err := responder.Run(ctx, agent.RunRequest{
		RunID:     runID,
		SessionID: input.SessionID,
		InputID:   string(message.Info.ID),
		AgentName: agent.DefaultAgentName,
		Input:     []agent.Message{agentMessage},
		Metadata: map[string]string{
			"transport":   "whatsapp",
			"chat_jid":    message.Info.Chat.String(),
			"user_phone":  input.Phone,
			"message_id":  string(message.Info.ID),
			"message_src": message.Info.SourceString(),
		},
	})
	if err != nil {
		logger.Error("agent.reply_failed",
			"run_id", runID,
			"chat_jid", message.Info.Chat.String(),
			"user_phone", input.Phone,
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		)
	}
	reply := resp.Output.Content
	if reply == "" {
		logger.Warn("whatsapp.reply.skipped",
			"run_id", runID,
			"chat_jid", message.Info.Chat.String(),
			"user_phone", input.Phone,
			"reason", "empty_agent_reply",
			"duration_ms", time.Since(startedAt).Milliseconds(),
		)
		return
	}
	sendErr, deliveryErr := sendReplyAndTrackDelivery(
		ctx,
		reply,
		err,
		func(reply string) error {
			return sendReply(ctx, client, logger, sentMessages, message.Info.Chat, runID, reply)
		},
		deliveries,
		input.SessionID,
		string(message.Info.ID),
	)
	if sendErr != nil {
		return
	}
	if deliveryErr != nil {
		logger.Warn("whatsapp.reply.delivery_receipt_failed",
			"run_id", runID,
			"chat_jid", message.Info.Chat.String(),
			"message_id", string(message.Info.ID),
			"error", deliveryErr,
		)
	}
}

func sendReplyAndTrackDelivery(ctx context.Context, reply string, runErr error, send func(string) error, deliveries DeliveryTracker, sessionID, inputID string) (sendErr, deliveryErr error) {
	if reply == "" || send == nil {
		return nil, nil
	}
	if err := send(reply); err != nil {
		return err, nil
	}
	if runErr != nil || deliveries == nil {
		return nil, nil
	}
	return nil, deliveries.MarkDelivered(ctx, sessionID, inputID)
}

func sendReply(ctx context.Context, client *whatsmeow.Client, logger *slog.Logger, sentMessages *sentMessageCache, chat types.JID, runID, reply string) error {
	startedAt := time.Now()
	msgID := client.GenerateMessageID()
	sentMessages.Add(msgID)
	_, err := client.SendMessage(ctx, chat, &waE2E.Message{
		Conversation: proto.String(reply),
	}, whatsmeow.SendRequestExtra{ID: msgID})
	if err != nil {
		logger.Warn("whatsapp.reply.send_failed",
			"run_id", runID,
			"chat_jid", chat.String(),
			"message_id", string(msgID),
			"reply_chars", len(reply),
			"duration_ms", time.Since(startedAt).Milliseconds(),
			"error", err,
		)
		return err
	}
	logger.Info("whatsapp.reply.sent",
		"run_id", runID,
		"chat_jid", chat.String(),
		"message_id", string(msgID),
		"reply_chars", len(reply),
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	return nil
}

func imageMIMEType(image *waE2E.ImageMessage) string {
	if image == nil {
		return defaultImageMIMEType
	}
	mimeType := strings.TrimSpace(image.GetMimetype())
	if mimeType == "" {
		return defaultImageMIMEType
	}
	return mimeType
}

func lidResolver(client *whatsmeow.Client) LIDResolver {
	if client == nil || client.Store == nil {
		return nil
	}
	return client.Store.LIDs
}

func selfJIDs(client *whatsmeow.Client) []types.JID {
	if client == nil || client.Store == nil {
		return nil
	}

	jids := make([]types.JID, 0, 2)
	if client.Store.ID != nil {
		jids = append(jids, *client.Store.ID)
	}
	if !client.Store.LID.IsEmpty() {
		jids = append(jids, client.Store.LID)
	}
	return jids
}

type sentMessageCache struct {
	mu  sync.Mutex
	ids map[types.MessageID]struct{}
}

func newSentMessageCache() *sentMessageCache {
	return &sentMessageCache{ids: make(map[types.MessageID]struct{})}
}

func (c *sentMessageCache) Add(id types.MessageID) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.ids[id] = struct{}{}
}

func (c *sentMessageCache) Contains(id types.MessageID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	_, ok := c.ids[id]
	return ok
}

func printQREvents(qrChan <-chan whatsmeow.QRChannelItem, out io.Writer, logger *slog.Logger) {
	for evt := range qrChan {
		switch evt.Event {
		case "code":
			_, _ = fmt.Fprintln(out, "Scan this QR code with WhatsApp Linked Devices:")
			qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, out)
		case "success":
			logger.Info("whatsapp.login.succeeded")
		case "timeout":
			logger.Warn("whatsapp.qr.timeout")
		case "error":
			logger.Warn("whatsapp.qr.error", "error", evt.Error)
		default:
			logger.Debug("whatsapp.qr.event", "event", evt.Event)
		}
	}
}

func whatsappMessageAttrs(message *events.Message) []any {
	if message == nil {
		return nil
	}
	return []any{
		"chat_jid", message.Info.Chat.String(),
		"message_id", string(message.Info.ID),
		"message_src", message.Info.SourceString(),
		"is_group", message.Info.IsGroup,
		"is_from_me", message.Info.IsFromMe,
	}
}
