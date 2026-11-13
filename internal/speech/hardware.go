// Copyright (c) 2026 Storm Dragon
// Authors: Storm Dragon, Angus Kola
// SPDX-License-Identifier: GPL-3.0-or-later

package speech

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.stormux.org/storm/screenreader-common/hardware"
)

// Hardware ports Python Cthulhu's serial protocols. One owner serializes text
// and settings; cancellation retires a blocked write before sending Ctrl+X.
type Hardware struct {
	mu         sync.Mutex
	ioMu       sync.Mutex
	fd         int
	synth      string
	generation uint64
}

type HardwareVoice struct{ Rate, Pitch, Volume *float64 }

func NewHardware(device, synth string, baud int) (*Hardware, error) {
	if !filepath.IsAbs(device) || strings.ContainsAny(device, "\x00\r\n") {
		return nil, errors.New("hardware speech requires an explicit serial device path")
	}
	switch synth {
	case "litetalk", "doubletalk", "tripletalk", "dectalk":
	default:
		return nil, errors.New("unsupported hardware speech synthesizer")
	}
	fd, err := open_serial(device, baud)
	if err != nil {
		return nil, err
	}
	return &Hardware{fd: fd, synth: synth}, nil
}

func hardware_bytes(synth, text string, voice HardwareVoice) []byte {
	profile := hardware.Serial(synth == "dectalk")
	var values [3]*float64
	for index, value := range []*float64{voice.Rate, voice.Pitch, voice.Volume} {
		if value == nil {
			continue
		}
		maximum := 9.0
		if index == 0 {
			maximum = 99
		}
		normalized := hardware.LegacyValue(*value, maximum)
		values[index] = &normalized
	}
	var data []byte
	for _, command := range profile.Commands(hardware.Parameters{Rate: values[0], Pitch: values[1], Volume: values[2]}) {
		data = append(data, command...)
	}
	return append(data, profile.Text(text)...)
}

func (client *Hardware) Speak(ctx context.Context, text string, voice HardwareVoice) error {
	if text == "" {
		return errors.New("speech text is empty")
	}
	client.mu.Lock()
	generation := client.generation
	client.mu.Unlock()
	client.ioMu.Lock()
	defer client.ioMu.Unlock()
	return client.write_serial(ctx, hardware_bytes(client.synth, text, voice), generation)
}

func (client *Hardware) write_serial(ctx context.Context, data []byte, generation uint64) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for len(data) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		client.mu.Lock()
		current := client.generation
		client.mu.Unlock()
		if generation != current {
			return context.Canceled
		}
		if client.fd < 0 {
			return errors.New("hardware speech is closed")
		}
		written, err := syscall.Write(client.fd, data[:min(256, len(data))])
		if written > 0 {
			data = data[written:]
		}
		if err == syscall.EINTR {
			continue
		}
		if err == syscall.EAGAIN || err == syscall.EWOULDBLOCK {
			timer := time.NewTimer(5 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("write hardware speech: %w", err)
		}
		if written == 0 {
			return errors.New("serial write returned zero bytes")
		}
	}
	return nil
}

func (client *Hardware) Cancel(ctx context.Context) error {
	client.mu.Lock()
	client.generation++
	generation := client.generation
	client.mu.Unlock()
	client.ioMu.Lock()
	defer client.ioMu.Unlock()
	if client.fd < 0 {
		return nil
	}
	if err := flush_serial(client.fd); err != nil {
		return err
	}
	return client.write_serial(ctx, hardware.Serial(client.synth == "dectalk").Cancel(), generation)
}

func (client *Hardware) Close(ctx context.Context) error {
	result := client.Cancel(ctx)
	client.ioMu.Lock()
	defer client.ioMu.Unlock()
	if client.fd >= 0 {
		result = errors.Join(result, syscall.Close(client.fd))
		client.fd = -1
	}
	return result
}
