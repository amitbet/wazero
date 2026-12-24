package wazero

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero/internal/leb128"
	"github.com/tetratelabs/wazero/internal/testing/binaryencoding"
	"github.com/tetratelabs/wazero/internal/testing/require"
	"github.com/tetratelabs/wazero/internal/u64"
	"github.com/tetratelabs/wazero/internal/wasm"
)

// TestTerminationCheck_preservesRegisters ensures that the exits into Go made by the termination check
// keep more live values than there are registers, both for integers and floats.
func TestTerminationCheck_preservesRegisters(t *testing.T) {
	const n = 40 // more than the number of registers of any architecture.
	i64, f64 := wasm.ValueTypeI64, wasm.ValueTypeF64
	var locals []wasm.ValueType
	for i := 0; i < n; i++ {
		locals = append(locals, i64)
	}
	for i := 0; i < n; i++ {
		locals = append(locals, f64)
	}
	idx := func(op wasm.Opcode, i int) []byte { return append([]byte{op}, leb128.EncodeUint32(uint32(i))...) }
	var body []byte
	add := func(bs ...[]byte) {
		for _, b := range bs {
			body = append(body, b...)
		}
	}
	for i := 0; i < n; i++ {
		add([]byte{wasm.OpcodeI64Const}, leb128.EncodeInt64(int64(i+1)), idx(wasm.OpcodeLocalSet, 1+i))
		add([]byte{wasm.OpcodeF64Const}, u64.LeBytes(math.Float64bits(float64(i+1))), idx(wasm.OpcodeLocalSet, 1+n+i))
	}
	add([]byte{wasm.OpcodeLoop, 0x40})
	for i := 0; i < n; i++ { // x[i] += x[i+1]*3, f[i] = f[i]*0.5 + f[i+1].
		next := (i + 1) % n
		add(idx(wasm.OpcodeLocalGet, 1+i), idx(wasm.OpcodeLocalGet, 1+next), []byte{wasm.OpcodeI64Const, 3, wasm.OpcodeI64Mul, wasm.OpcodeI64Add}, idx(wasm.OpcodeLocalSet, 1+i))
		add(idx(wasm.OpcodeLocalGet, 1+n+i), []byte{wasm.OpcodeF64Const}, u64.LeBytes(math.Float64bits(0.5)), []byte{wasm.OpcodeF64Mul},
			idx(wasm.OpcodeLocalGet, 1+n+next), []byte{wasm.OpcodeF64Add}, idx(wasm.OpcodeLocalSet, 1+n+i))
	}
	add(idx(wasm.OpcodeLocalGet, 0), []byte{wasm.OpcodeI64Const, 1, wasm.OpcodeI64Sub}, idx(wasm.OpcodeLocalTee, 0),
		[]byte{wasm.OpcodeI64Eqz, wasm.OpcodeI32Eqz, wasm.OpcodeBrIf, 0, wasm.OpcodeEnd, wasm.OpcodeI64Const, 0})
	for i := 0; i < n; i++ {
		add(idx(wasm.OpcodeLocalGet, 1+i), []byte{wasm.OpcodeI64Xor}, idx(wasm.OpcodeLocalGet, 1+n+i), []byte{wasm.OpcodeI64ReinterpretF64, wasm.OpcodeI64Add})
	}
	add([]byte{wasm.OpcodeEnd})

	bin := binaryencoding.EncodeModule(&wasm.Module{
		TypeSection:     []wasm.FunctionType{{Params: []wasm.ValueType{i64}, Results: []wasm.ValueType{i64}}},
		FunctionSection: []wasm.Index{0},
		CodeSection:     []wasm.Code{{LocalTypes: locals, Body: body}},
		ExportSection:   []wasm.Export{{Name: "f", Type: wasm.ExternTypeFunc, Index: 0}},
		NameSection:     &wasm.NameSection{ModuleName: "m", FunctionNames: wasm.NameMap{{Index: 0, Name: "f"}}},
	})

	expected := func(iters int) uint64 {
		var x [n]uint64
		var f [n]float64
		for i := range x {
			x[i], f[i] = uint64(i+1), float64(i+1)
		}
		for ; iters > 0; iters-- {
			for i := range x {
				x[i] += x[(i+1)%n] * 3
				half := f[i] * 0.5
				f[i] = float64(half) + f[(i+1)%n]
			}
		}
		var r uint64
		for i := range x {
			r = (r ^ x[i]) + math.Float64bits(f[i])
		}
		return r
	}

	ctx := context.Background()
	r := NewRuntimeWithConfig(ctx, NewRuntimeConfig().WithCloseOnContextDone(true))
	defer r.Close(ctx)
	m, err := r.Instantiate(ctx, bin)
	require.NoError(t, err)
	const iters = 100_000 // several times the fuel.
	res, err := m.ExportedFunction("f").Call(ctx, iters)
	require.NoError(t, err)
	require.Equal(t, expected(iters), res[0])

	// Cancellation must still stop the loop while values are kept in registers.
	timeout, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	_, err = m.ExportedFunction("f").Call(timeout, 1<<62)
	require.Error(t, err)
	t.Log(err)
	require.True(t, strings.Contains(err.Error(), "deadline"))
}
