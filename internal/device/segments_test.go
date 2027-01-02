package device

import (
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"gabe565.com/castsponsorskip/internal/config"
	"gabe565.com/castsponsorskip/internal/sponsorblock"
	"github.com/buger/jsonparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/vishen/go-chromecast/application"
	"github.com/vishen/go-chromecast/cast"
	mockCast "github.com/vishen/go-chromecast/cast/mocks"
	pb "github.com/vishen/go-chromecast/cast/proto"
)

// newSeekRecordingApp starts an application against a mock connection that
// reports a playing YouTube video and records the time of every SEEK sent.
func newSeekRecordingApp(t *testing.T, firstSeekErr error) (*application.Application, func() []float64) {
	t.Helper()
	recvChan := make(chan *pb.CastMessage, 5)
	var mu sync.Mutex
	var seeks []float64

	// go-chromecast registers to wait for a reply only after Send returns,
	// so reply asynchronously to avoid racing it into a 5s timeout.
	reply := func(msg *pb.CastMessage) {
		time.AfterFunc(10*time.Millisecond, func() { recvChan <- msg })
	}

	conn := &mockCast.Conn{}
	conn.On("MsgChan").Return(recvChan)
	conn.On("Start", mock.Anything, mock.Anything).Return(nil)
	conn.On("Send", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(requestID int, msg cast.Payload, _, _, namespace string) error {
			payload, err := json.Marshal(msg)
			require.NoError(t, err)
			payloadType, _ := jsonparser.GetString(payload, "type")

			switch {
			case payloadType == "GET_STATUS" && namespace == "urn:x-cast:com.google.cast.receiver":
				resp := cast.ReceiverStatusResponse{
					Type: "RECEIVER_STATUS", RequestId: requestID,
				}
				resp.Status.Applications = []cast.Application{
					{AppId: "233637DE", DisplayName: "YouTube", TransportId: "transport-1"},
				}
				reply(castMessage(t, resp))
			case payloadType == "GET_STATUS" && namespace == "urn:x-cast:com.google.cast.media":
				reply(castMessage(t, cast.MediaStatusResponse{
					Type: "MEDIA_STATUS", RequestId: requestID,
					Status: []cast.Media{{MediaSessionId: 1, PlayerState: StatePlaying}},
				}))
			case payloadType == "SEEK":
				currentTime, err := jsonparser.GetFloat(payload, "currentTime")
				require.NoError(t, err)
				mu.Lock()
				seeks = append(seeks, currentTime)
				defer mu.Unlock()
				if len(seeks) == 1 {
					return firstSeekErr
				}
			}
			return nil
		})

	app := application.NewApplication(
		application.WithConnection(conn),
		application.WithCacheDisabled(true),
	)
	require.NoError(t, app.Start("127.0.0.1", 8009))

	return app, func() []float64 {
		mu.Lock()
		defer mu.Unlock()
		return seeks
	}
}

func TestDevice_handleSegments(t *testing.T) {
	intro := sponsorblock.Segment{Segment: [2]float32{0, 3}, Category: "intro", ActionType: sponsorblock.ActionTypeSkip}
	sponsor := sponsorblock.Segment{
		Segment:    [2]float32{100, 130},
		Category:   "sponsor",
		ActionType: sponsorblock.ActionTypeSkip,
	}

	tests := []struct {
		name      string
		positions []float32
		wantSeeks []float64
	}{
		{
			name:      "skips segment at video start",
			positions: []float32{0.5},
			wantSeeks: []float64{3.1},
		},
		{
			name:      "skips segment reached by normal playback",
			positions: []float32{98, 99, 100.5},
			wantSeeks: []float64{130.1},
		},
		{
			name:      "skips segment reached by seeking forward",
			positions: []float32{10, 110},
			wantSeeks: []float64{130.1},
		},
		{
			// #78: right before a mid-roll ad, the device briefly reports the ad's
			// position, which lands in the intro and must not seek the video back.
			name:      "ignores ad position before mid-roll",
			positions: []float32{900, 0.5, 1.5},
			wantSeeks: nil,
		},
		{
			name:      "ignores seeking back into a skipped segment",
			positions: []float32{200, 110, 111},
			wantSeeks: nil,
		},
		{
			name:      "skips segment when jump is within tolerance",
			positions: []float32{134, 125},
			wantSeeks: []float64{130.1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, seeks := newSeekRecordingApp(t, nil)
			d := &Device{
				config:         &config.Config{IgnoreSegmentDuration: time.Minute},
				app:            app,
				logger:         slog.New(slog.DiscardHandler),
				segments:       []sponsorblock.Segment{intro, sponsor},
				prevSegmentIdx: NoSkippedSegment,
				mutedSegmentID: NoMutedSegment,
				lastPosition:   NoPosition,
			}

			for _, pos := range tt.positions {
				d.handleSegments(&cast.Media{CurrentTime: pos}, &cast.Volume{})
			}

			got := seeks()
			if tt.wantSeeks == nil {
				assert.Empty(t, got)
			} else {
				assert.InDeltaSlice(t, tt.wantSeeks, got, 0.001)
			}
		})
	}
}

func TestDevice_failedSeek(t *testing.T) {
	app, seeks := newSeekRecordingApp(t, io.ErrClosedPipe)
	d := &Device{
		config: &config.Config{IgnoreSegmentDuration: time.Minute},
		app:    app,
		logger: slog.New(slog.DiscardHandler),
		segments: []sponsorblock.Segment{
			{Segment: [2]float32{10, 20}, ActionType: sponsorblock.ActionTypeSkip},
			{Segment: [2]float32{20, 30}, ActionType: sponsorblock.ActionTypeSkip},
		},
		prevSegmentIdx: NoSkippedSegment,
		lastPosition:   NoPosition,
	}
	media := &cast.Media{CurrentTime: 12}
	d.handleSegments(media, &cast.Volume{})
	assert.Equal(t, []float64{20.1}, seeks())
	assert.Equal(t, float32(12), media.CurrentTime)
	assert.Equal(t, float32(12), d.lastPosition)

	// The next update can retry the failed seek and skip both adjacent segments.
	media.CurrentTime = 13
	d.handleSegments(media, &cast.Volume{})
	assert.Equal(t, []float64{20.1, 20.1, 30.1}, seeks())
	assert.Equal(t, float32(30), d.lastPosition)
}
