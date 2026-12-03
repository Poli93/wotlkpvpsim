//go:build wasm
// +build wasm

package main

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"syscall/js"

	"github.com/wowsims/wotlk/sim"
	"github.com/wowsims/wotlk/sim/core"
	proto "github.com/wowsims/wotlk/sim/core/proto"
	protojson "google.golang.org/protobuf/encoding/protojson"
	googleProto "google.golang.org/protobuf/proto"
)

func init() {
	sim.RegisterAll()
}

func main() {
	c := make(chan struct{}, 0)

	js.Global().Set("computeStats", js.FuncOf(computeStats))
	js.Global().Set("computeStatsJson", js.FuncOf(computeStatsJson))
	js.Global().Set("raidSim", js.FuncOf(raidSim))
	js.Global().Set("raidSimJson", js.FuncOf(raidSimJson))
	js.Global().Set("raidSimAsync", js.FuncOf(raidSimAsync))
	js.Global().Set("statWeights", js.FuncOf(statWeights))
	js.Global().Set("statWeightsAsync", js.FuncOf(statWeightsAsync))
	js.Global().Set("bulkSimAsync", js.FuncOf(bulkSimAsync))
	js.Global().Set("raidSimRequestSplit", js.FuncOf(raidSimRequestSplit))
	js.Global().Set("bulkSimCandidates", js.FuncOf(bulkSimCandidates))
	js.Global().Set("raidSimResultCombination", js.FuncOf(raidSimResultCombination))
	js.Global().Set("statWeightRequests", js.FuncOf(statWeightRequests))
	js.Global().Set("statWeightCompute", js.FuncOf(statWeightCompute))
	js.Global().Call("wasmready")
	<-c
}

func computeStats(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			errStr := ""
			switch errt := err.(type) {
			case string:
				errStr = errt
			case error:
				errStr = errt.Error()
			}

			errStr += "\nStack Trace:\n" + string(debug.Stack())
			result := &proto.ComputeStatsResult{
				ErrorResult: errStr,
			}
			outbytes, err := googleProto.Marshal(result)
			if err != nil {
				log.Printf("[ERROR] Failed to marshal error (%s) result: %s", errStr, err.Error())
				return
			}
			outArray := js.Global().Get("Uint8Array").New(len(outbytes))
			js.CopyBytesToJS(outArray, outbytes)
			response = outArray
		}
	}()
	csr := &proto.ComputeStatsRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), csr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	result := core.ComputeStats(csr)

	outbytes, err := googleProto.Marshal(result)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return nil
	}

	outArray := js.Global().Get("Uint8Array").New(len(outbytes))
	js.CopyBytesToJS(outArray, outbytes)

	response = outArray
	return response
}

func computeStatsJson(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			errStr := ""
			switch errt := err.(type) {
			case string:
				errStr = errt
			case error:
				errStr = errt.Error()
			}

			errStr += "\nStack Trace:\n" + string(debug.Stack())
			result := &proto.ComputeStatsResult{
				ErrorResult: errStr,
			}

			output, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(result)
			if err != nil {
				log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
			}
			response = js.ValueOf(string(output))
		}
	}()
	csr := &proto.ComputeStatsRequest{}
	log.Printf("Compute stats request: %s", getArgsJson(args[0]))
	if err := protojson.Unmarshal(getArgsJson(args[0]), csr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	result := core.ComputeStats(csr)

	output, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(result)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return nil
	}
	response = js.ValueOf(string(output))
	return response
}

func raidSim(this js.Value, args []js.Value) interface{} {
	rsr := &proto.RaidSimRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), rsr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	result := core.RunRaidSim(rsr)

	outbytes, err := googleProto.Marshal(result)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return nil
	}

	outArray := js.Global().Get("Uint8Array").New(len(outbytes))
	js.CopyBytesToJS(outArray, outbytes)

	return outArray
}

func raidSimJson(this js.Value, args []js.Value) interface{} {
	rsr := &proto.RaidSimRequest{}
	if err := protojson.Unmarshal(getArgsJson(args[0]), rsr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	result := core.RunRaidSim(rsr)

	output, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(result)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return nil
	}
	response := js.ValueOf(string(output))
	return response
}

func raidSimAsync(this js.Value, args []js.Value) interface{} {
	rsr := &proto.RaidSimRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), rsr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	reporter := make(chan *proto.ProgressMetrics, 100)

	go core.RunRaidSimAsync(rsr, reporter)
	return processAsyncProgress(args[1], reporter)
}

func statWeights(this js.Value, args []js.Value) interface{} {
	swr := &proto.StatWeightsRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), swr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	result := core.StatWeights(swr)

	outbytes, err := googleProto.Marshal(result)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return nil
	}

	outArray := js.Global().Get("Uint8Array").New(len(outbytes))
	js.CopyBytesToJS(outArray, outbytes)

	return outArray
}

func statWeightsAsync(this js.Value, args []js.Value) interface{} {
	rsr := &proto.StatWeightsRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), rsr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	reporter := make(chan *proto.ProgressMetrics, 100)
	core.StatWeightsAsync(rsr, reporter)

	result := processAsyncProgress(args[1], reporter)
	return result
}

func bulkSimAsync(this js.Value, args []js.Value) interface{} {
	rsr := &proto.BulkSimRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), rsr); err != nil {
		log.Printf("Failed to parse request: %s", err)
		return nil
	}
	reporter := make(chan *proto.ProgressMetrics, 100)
	// for now just use context.Background() until we can figure out the best way to handle
	// allowing front end to cancel.
	core.RunBulkSimAsync(context.Background(), rsr, reporter)

	result := processAsyncProgress(args[1], reporter)
	return result
}

// Multi-core helpers: the UI splits a sim over several web workers (one lib.wasm each) and has
// one of them merge the results.

func raidSimRequestSplit(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			response = toJSBinary(&proto.RaidSimRequestSplitResult{ErrorResult: panicMessage(err)})
		}
	}()
	req := &proto.RaidSimRequestSplitRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), req); err != nil {
		return toJSBinary(&proto.RaidSimRequestSplitResult{ErrorResult: "Failed to parse request: " + err.Error()})
	}
	return toJSBinary(core.SplitRaidSimRequest(req))
}

// Multi-core batch sim: every combination of a batch, which the UI then sims over all workers.
func bulkSimCandidates(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			response = toJSBinary(&proto.BulkSimCandidatesResult{ErrorResult: panicMessage(err)})
		}
	}()
	req := &proto.BulkSimRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), req); err != nil {
		return toJSBinary(&proto.BulkSimCandidatesResult{ErrorResult: "Failed to parse request: " + err.Error()})
	}
	return toJSBinary(core.BulkSimCandidates(req))
}

func raidSimResultCombination(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			response = toJSBinary(&proto.RaidSimResult{ErrorResult: panicMessage(err)})
		}
	}()
	req := &proto.RaidSimResultCombinationRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), req); err != nil {
		return toJSBinary(&proto.RaidSimResult{ErrorResult: "Failed to parse request: " + err.Error()})
	}
	return toJSBinary(core.CombineRaidSimResults(req))
}

func statWeightRequests(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			response = toJSBinary(&proto.StatWeightRequestsData{ErrorResult: panicMessage(err)})
		}
	}()
	req := &proto.StatWeightsRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), req); err != nil {
		return toJSBinary(&proto.StatWeightRequestsData{ErrorResult: "Failed to parse request: " + err.Error()})
	}
	return toJSBinary(core.StatWeightRequests(req))
}

func statWeightCompute(this js.Value, args []js.Value) (response interface{}) {
	defer func() {
		if err := recover(); err != nil {
			response = toJSBinary(&proto.StatWeightsResult{ErrorResult: panicMessage(err)})
		}
	}()
	req := &proto.StatWeightsCalcRequest{}
	if err := googleProto.Unmarshal(getArgsBinary(args[0]), req); err != nil {
		return toJSBinary(&proto.StatWeightsResult{ErrorResult: "Failed to parse request: " + err.Error()})
	}
	return toJSBinary(core.StatWeightCompute(req))
}

func panicMessage(err interface{}) string {
	errStr := ""
	switch errt := err.(type) {
	case string:
		errStr = errt
	case error:
		errStr = errt.Error()
	default:
		errStr = fmt.Sprintf("%v", errt)
	}
	return errStr + "\nStack Trace:\n" + string(debug.Stack())
}

func toJSBinary(msg googleProto.Message) js.Value {
	outbytes, err := googleProto.Marshal(msg)
	if err != nil {
		log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
		return js.Undefined()
	}
	outArray := js.Global().Get("Uint8Array").New(len(outbytes))
	js.CopyBytesToJS(outArray, outbytes)
	return outArray
}

// Assumes args[0] is a Uint8Array
func getArgsBinary(value js.Value) []byte {
	data := make([]byte, value.Get("length").Int())
	js.CopyBytesToGo(data, value)
	return data
}

func getArgsJson(value js.Value) []byte {
	str := value.String()
	return []byte(str)
}

func processAsyncProgress(progFunc js.Value, reporter chan *proto.ProgressMetrics) js.Value {
reader:
	for {
		// TODO: cleanup so we dont collect these
		select {
		case progMetric, ok := <-reporter:
			if !ok {
				break reader
			}
			outbytes, err := googleProto.Marshal(progMetric)
			if err != nil {
				log.Printf("[ERROR] Failed to marshal result: %s", err.Error())
				return js.Undefined()
			}

			outArray := js.Global().Get("Uint8Array").New(len(outbytes))
			js.CopyBytesToJS(outArray, outbytes)
			progFunc.Invoke(outArray)

			if progMetric.FinalWeightResult != nil || progMetric.FinalRaidResult != nil || progMetric.FinalBulkResult != nil {
				return outArray
			}
		}
	}

	return js.Undefined()
}
