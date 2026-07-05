package whatsapp

import (
	"context"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"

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

// Run connects the WhatsApp client and handles allowlisted private messages until ctx is canceled.
func Run(ctx context.Context, client *whatsmeow.Client, responder Responder, allowed *AllowedPhones, out io.Writer, logger *log.Logger) error {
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
		logger = log.New(io.Discard, "", 0)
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
		input, ok, err := ExtractPrivateInput(ctx, message, allowed, lidResolver(client), selfJIDs(client), sentMessages.Contains)
		if err != nil {
			logger.Printf("resolve whatsapp private chat %s: %v", message.Info.Chat.String(), err)
			return
		}
		if !ok {
			return
		}
		go handleMessage(ctx, client, responder, logger, sentMessages, message, input)
	})

	if err := client.Connect(); err != nil {
		return fmt.Errorf("connect whatsapp: %w", err)
	}
	logger.Println("KitchenOS WhatsApp bot is running")

	<-ctx.Done()
	client.Disconnect()
	return nil
}

func handleMessage(ctx context.Context, client *whatsmeow.Client, responder Responder, logger *log.Logger, sentMessages *sentMessageCache, message *events.Message, input Input) {
	agentMessage := agent.Message{
		Role:    agent.RoleUser,
		Content: input.Text,
	}
	if input.Image != nil {
		if input.Image.GetFileLength() > maxImageBytes {
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, imageTooLargeReply)
			return
		}
		data, err := client.Download(ctx, input.Image)
		if err != nil {
			logger.Printf("download whatsapp image from %s: %v", message.Info.Chat.String(), err)
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, imageDownloadReply)
			return
		}
		if len(data) > maxImageBytes {
			sendReply(ctx, client, logger, sentMessages, message.Info.Chat, imageTooLargeReply)
			return
		}
		agentMessage.Attachments = []agent.Attachment{{
			Kind:     agent.AttachmentKindImage,
			MIMEType: imageMIMEType(input.Image),
			Data:     data,
		}}
	}

	resp, err := responder.Run(ctx, agent.RunRequest{
		RunID:     string(message.Info.ID),
		SessionID: input.SessionID,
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
		logger.Printf("agent reply error for chat %s: %v", message.Info.Chat.String(), err)
	}
	reply := resp.Output.Content
	if reply == "" {
		return
	}
	sendReply(ctx, client, logger, sentMessages, message.Info.Chat, reply)
}

func sendReply(ctx context.Context, client *whatsmeow.Client, logger *log.Logger, sentMessages *sentMessageCache, chat types.JID, reply string) {
	msgID := client.GenerateMessageID()
	sentMessages.Add(msgID)
	_, err := client.SendMessage(ctx, chat, &waE2E.Message{
		Conversation: proto.String(reply),
	}, whatsmeow.SendRequestExtra{ID: msgID})
	if err != nil {
		logger.Printf("send whatsapp reply to %s: %v", chat.String(), err)
	}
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

func printQREvents(qrChan <-chan whatsmeow.QRChannelItem, out io.Writer, logger *log.Logger) {
	for evt := range qrChan {
		switch evt.Event {
		case "code":
			_, _ = fmt.Fprintln(out, "Scan this QR code with WhatsApp Linked Devices:")
			qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, out)
		case "success":
			logger.Println("WhatsApp login succeeded")
		case "timeout":
			logger.Println("WhatsApp QR login timed out")
		case "error":
			logger.Printf("WhatsApp QR login error: %v", evt.Error)
		default:
			logger.Printf("WhatsApp QR event: %s", evt.Event)
		}
	}
}
