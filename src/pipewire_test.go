package main

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

const sourceNode = `{"id":0,"type":"PipeWire:Interface:Node","info":{"props":{"media.class":"Audio/Source"}}}`
const inputNode = `{"id":2,"type":"PipeWire:Interface:Node","info":{"state":"running","props":{"media.class":"Stream/Input/Audio"}}}`
const captureLink = `{"id":3,"type":"PipeWire:Interface:Link","info":{"state":"active","output-node-id":0,"input-node-id":2}}`
const captureGraph = "[" + sourceNode + "," + inputNode + "," + captureLink + "]"

func TestAutoPredicate(t *testing.T) {
	tests := map[string]string{
		"physical source with ID zero":   captureGraph,
		"Noctalia Spectrum sink monitor": strings.Replace(captureGraph, "Audio/Source", "Audio/Sink", 1),
		"virtual source":                 strings.Replace(captureGraph, "Audio/Source", "Audio/Source/Virtual", 1),
		"idle input":                     strings.Replace(captureGraph, "running", "idle", 1),
		"inactive link":                  strings.Replace(captureGraph, "active", "paused", 1),
		"unlinked input":                 "[" + inputNode + "]",
		"missing source ID":              strings.Replace(captureGraph, `"id":0,`, "", 1),
		"null source ID":                 strings.Replace(captureGraph, `"id":0`, `"id":null`, 1),
		"missing output ID":              strings.Replace(captureGraph, `"output-node-id":0,`, "", 1),
		"null output ID":                 strings.Replace(captureGraph, `"output-node-id":0`, `"output-node-id":null`, 1),
		"null input ID":                  strings.Replace(captureGraph, `"input-node-id":2`, `"input-node-id":null`, 1),
		"null fields":                    `[null,{},{"type":"PipeWire:Interface:Node","info":null},{"type":"PipeWire:Interface:Node","id":0,"info":{"state":null,"props":null}}]`,
	}
	for name, graph := range tests {
		t.Run(name, func(t *testing.T) {
			objects, err := pwObjects([]byte(graph), false)
			if err != nil {
				t.Fatal(err)
			}
			on, ids, err := evaluateAuto(objects)
			if err != nil || on != (graph == captureGraph) {
				t.Fatalf("AUTO = %v, error = %v", on, err)
			}
			if on && !reflect.DeepEqual(ids, map[uint32]struct{}{0: {}, 2: {}, 3: {}}) {
				t.Fatalf("unexpected snapshot IDs: %v", ids)
			}
		})
	}
}

func TestFragmentedMonitorEvents(t *testing.T) {
	input := `[{"id":17,"type":"PipeWire:Interface:Client","info":{"props":{"label":"a [ \"quoted\" ] string"}}},{"id":17,"info":null}]` +
		`{"id":0,"type":"PipeWire:Interface:Client","info":null}` +
		`[{"id":0},{"info":null},{"id":null,"info":null}]` +
		`{"id":0,"info":null}` +
		`[{"type":"PipeWire:Interface:Node","info":null}]` +
		`[{"type":"PipeWire:Interface:Link"}]`
	decoder := json.NewDecoder(iotest.OneByteReader(strings.NewReader(input)))
	known := map[uint32]struct{}{0: {}}
	for i, want := range []bool{false, false, false, true, true, true} {
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			t.Fatal(err)
		}
		objects, err := pwObjects(raw, true)
		if err != nil {
			t.Fatal(err)
		}
		if relevant := relevantEvent(objects, known); relevant != want {
			t.Errorf("event %d: relevant = %v, want %v", i, relevant, want)
		}
	}
	var raw json.RawMessage
	if err := decoder.Decode(&raw); !errors.Is(err, io.EOF) {
		t.Fatalf("end of stream: %v", err)
	}
}
