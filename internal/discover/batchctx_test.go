package discover

import (
	"context"
	"io/fs"
	"slices"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

// #716: every model call of a batch carries that batch's number in its
// context, a failed batch's too, so the caller can count only the files of
// batches that reached the transport; a call discovery did not make
// carries none.
func TestCallsCarryTheirBatch(t *testing.T) {
	files, paths := smallFiles(MaxFilesPerBatch + 2) // two batches at tier M
	tests := []struct {
		name  string
		reply replyFunc
		want  []uint32 // the batch of every call, in send order
	}{
		{"valid replies", honestReply, []uint32{1, 2}},
		{"invalid replies", func([]promptSection) ([]byte, error) { return []byte("not json"), nil }, []uint32{1, 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []uint32
			send := func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
				got = append(got, CallBatch(ctx))
				prompt, err := userTurn(c.Payload)
				if err != nil {
					return nil, err
				}
				content, err := tt.reply(parseSections(prompt))
				if err != nil {
					return nil, err
				}
				body, err := chatCompletion(content)
				return &gateway.Reply{ID: "fake", Status: 200, Body: body}, err
			}
			d := Discoverer{
				Redactor: newRedactor(t), Model: newClient(t, send), Tier: TierM, Seed: testSeed,
				Read: func(p string) ([]byte, error) {
					s, ok := files[p]
					if !ok {
						return nil, fs.ErrNotExist
					}
					return []byte(s), nil
				},
			}
			res, _ := d.Run(context.Background(), paths)
			if !slices.Equal(got, tt.want) {
				t.Errorf("call batches %v, want %v", got, tt.want)
			}
			for _, f := range res.Files {
				if !slices.Contains(got, f.Batch) {
					t.Errorf("file %d in batch %d, which no call carried", f.ID, f.Batch)
				}
			}
		})
	}
	if b := CallBatch(context.Background()); b != 0 {
		t.Errorf("a call outside discovery carries batch %d", b)
	}
}
