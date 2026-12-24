package wazero

import (
	"context"
	"testing"

	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/internal/testing/binaryencoding"
	"github.com/tetratelabs/wazero/internal/testing/require"
	"github.com/tetratelabs/wazero/internal/wasm"
)

// TestHostListener_callerSourceOffset ensures that a listener on a host function sees the
// source offset of the call site in a guest compiled without listeners or DWARF.
func TestHostListener_callerSourceOffset(t *testing.T) {
	ctx := context.Background()
	r := NewRuntimeWithConfig(ctx, NewRuntimeConfigCompiler())
	defer r.Close(ctx)

	var offsets []uint64
	listener := experimental.FunctionListenerFunc(func(_ context.Context, _ api.Module, _ api.FunctionDefinition, _ []uint64, si experimental.StackIterator) {
		for si.Next() {
			offsets = append(offsets, si.Function().SourceOffsetForPC(si.ProgramCounter()))
		}
	})
	factory := experimental.FunctionListenerFactoryFunc(func(api.FunctionDefinition) experimental.FunctionListener { return listener })
	_, err := r.NewHostModuleBuilder("h").NewFunctionBuilder().WithFunc(func() {}).Export("log").
		Instantiate(experimental.WithFunctionListenerFactory(ctx, factory))
	require.NoError(t, err)

	bin := binaryencoding.EncodeModule(&wasm.Module{
		TypeSection:     []wasm.FunctionType{{}},
		ImportSection:   []wasm.Import{{Module: "h", Name: "log", Type: wasm.ExternTypeFunc, DescFunc: 0}},
		FunctionSection: []wasm.Index{0},
		CodeSection:     []wasm.Code{{Body: []byte{wasm.OpcodeNop, wasm.OpcodeCall, 0, wasm.OpcodeEnd}}},
		ExportSection:   []wasm.Export{{Name: "run", Type: wasm.ExternTypeFunc, Index: 1}},
	})
	m, err := r.Instantiate(ctx, bin) // no listeners for the guest.
	require.NoError(t, err)
	_, err = m.ExportedFunction("run").Call(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, len(offsets))
	require.NotEqual(t, uint64(0), offsets[1])
}
