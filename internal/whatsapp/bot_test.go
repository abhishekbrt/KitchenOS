package whatsapp

import (
	"context"
	"errors"
	"testing"
)

type fakeDeliveryTracker struct {
	calls     int
	sessionID string
	inputID   string
	err       error
}

func (f *fakeDeliveryTracker) MarkDelivered(_ context.Context, sessionID, inputID string) error {
	f.calls++
	f.sessionID = sessionID
	f.inputID = inputID
	return f.err
}

func TestSendReplyAndTrackDelivery(t *testing.T) {
	runErr := errors.New("agent failed")
	sendErr := errors.New("send failed")
	deliveryErr := errors.New("receipt failed")
	tests := []struct {
		name             string
		reply            string
		runErr           error
		sendErr          error
		deliveryErr      error
		wantSendCalls    int
		wantDeliveryCall int
		wantSendErr      error
		wantDeliveryErr  error
	}{
		{
			name:             "successful run and send marks delivery",
			reply:            "Dinner is ready.",
			wantSendCalls:    1,
			wantDeliveryCall: 1,
		},
		{
			name:          "runner error sends fallback without marking delivery",
			reply:         "Please try again.",
			runErr:        runErr,
			wantSendCalls: 1,
		},
		{
			name:          "send failure leaves delivery pending",
			reply:         "Dinner is ready.",
			sendErr:       sendErr,
			wantSendCalls: 1,
			wantSendErr:   sendErr,
		},
		{
			name: "empty output does nothing",
		},
		{
			name:             "delivery error is returned separately",
			reply:            "Dinner is ready.",
			deliveryErr:      deliveryErr,
			wantSendCalls:    1,
			wantDeliveryCall: 1,
			wantDeliveryErr:  deliveryErr,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := &fakeDeliveryTracker{err: tt.deliveryErr}
			sendCalls := 0
			sentReply := ""
			gotSendErr, gotDeliveryErr := sendReplyAndTrackDelivery(
				context.Background(), tt.reply, tt.runErr,
				func(reply string) error {
					sendCalls++
					sentReply = reply
					return tt.sendErr
				},
				tracker, "user-1", "message-1",
			)
			if !errors.Is(gotSendErr, tt.wantSendErr) {
				t.Fatalf("send error = %v, want %v", gotSendErr, tt.wantSendErr)
			}
			if !errors.Is(gotDeliveryErr, tt.wantDeliveryErr) {
				t.Fatalf("delivery error = %v, want %v", gotDeliveryErr, tt.wantDeliveryErr)
			}
			if sendCalls != tt.wantSendCalls {
				t.Fatalf("send calls = %d, want %d", sendCalls, tt.wantSendCalls)
			}
			if sendCalls > 0 && sentReply != tt.reply {
				t.Fatalf("sent reply = %q, want %q", sentReply, tt.reply)
			}
			if tracker.calls != tt.wantDeliveryCall {
				t.Fatalf("delivery calls = %d, want %d", tracker.calls, tt.wantDeliveryCall)
			}
			if tracker.calls > 0 && (tracker.sessionID != "user-1" || tracker.inputID != "message-1") {
				t.Fatalf("delivery identifiers = %q/%q", tracker.sessionID, tracker.inputID)
			}
		})
	}
}
