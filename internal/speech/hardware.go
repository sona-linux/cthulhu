// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import (
	"context"
	"errors"
	"sync"
	"time"

	"git.stormux.org/storm/screenreader-common/hardware"
	"git.stormux.org/storm/screenreader-common/hardware/transport"
)

// unpacedWriteTimeout bounds one utterance on serial synthesizers without
// flow control, where a write that cannot drain means the device is gone.
// DECtalk serial uses XON/XOFF and may pause output for as long as its
// buffer takes to speak, so it, like DECtalk USB, relies on cancellation.
const unpacedWriteTimeout = 5 * time.Second

// Hardware drives one hardware synthesizer through the shared transport.
// One owner serializes text; cancellation retires a blocked write without
// waiting for it and sends the synthesizer's immediate stop command.
type Hardware struct {
	mu         sync.Mutex // Guards generation and closed; never held during I/O.
	ioMu       sync.Mutex // Serializes utterances.
	port       transport.Port
	synth      string
	protocol   hardware.Protocol
	paced      bool
	generation uint64
	closed     bool
}

type HardwareVoice struct{ Rate, Pitch, Volume *float64 }

// NewHardware opens synth on device. DECtalk USB ignores device and baud.
func NewHardware(device, synth string, baud int) (*Hardware, error) {
	port, err := transport.Open(synth, device, baud)
	if err != nil {
		return nil, err
	}
	return &Hardware{port: port, synth: synth, protocol: hardwareProtocol(synth), paced: synth == "dectalk" || synth == "dectalk-usb"}, nil
}

func hardwareProtocol(synth string) hardware.Protocol {
	if synth == "dectalk-usb" {
		return hardware.DECtalkUSB()
	}
	return hardware.Serial(synth == "dectalk")
}

func hardwareBytes(synth, text string, voice HardwareVoice) []byte {
	profile := hardwareProtocol(synth)
	var data []byte
	for _, command := range profile.Commands(hardware.Parameters{Rate: voice.Rate, Pitch: voice.Pitch, Volume: voice.Volume}) {
		data = append(data, command...)
	}
	return append(data, profile.Text(text)...)
}

func (client *Hardware) Speak(ctx context.Context, text string, voice HardwareVoice) error {
	if text == "" {
		return errors.New("speech text is empty")
	}
	client.mu.Lock()
	generation, closed := client.generation, client.closed
	client.mu.Unlock()
	if closed {
		return errors.New("hardware speech is closed")
	}
	data := hardwareBytes(client.synth, text, voice)
	if !client.paced {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, unpacedWriteTimeout)
		defer cancel()
	}
	client.ioMu.Lock()
	defer client.ioMu.Unlock()
	err := client.port.Write(data, func() bool {
		if ctx.Err() != nil {
			return true
		}
		client.mu.Lock()
		defer client.mu.Unlock()
		return client.closed || client.generation != generation
	})
	if errors.Is(err, transport.ErrCanceled) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return context.Canceled
	}
	return err
}

// Cancel retires the current utterance and sends the stop command. It does
// not wait for a blocked write; the transport discards its remaining text.
func (client *Hardware) Cancel(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	client.mu.Lock()
	client.generation++
	closed := client.closed
	client.mu.Unlock()
	if closed {
		return nil
	}
	return client.port.Cancel(client.protocol.Cancel())
}

func (client *Hardware) Close(ctx context.Context) error {
	result := client.Cancel(ctx)
	client.mu.Lock()
	if client.closed {
		client.mu.Unlock()
		return nil
	}
	client.closed = true
	client.mu.Unlock()
	client.port.Close()
	return result
}
