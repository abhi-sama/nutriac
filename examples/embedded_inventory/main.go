package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"

	"github.com/nutria-lang/nutriac"
)

//go:embed inventory.nutria.txt
var program string

type warehouse struct {
	stock, reads, writes int64
}

func (w *warehouse) module() nutria.HostModule {
	return nutria.HostModule{
		Path: "host/inventory",
		Records: []nutria.HostRecord{
			{Name: "Item", Fields: []nutria.HostField{{Name: "sku", Type: "String"}, {Name: "onHand", Type: "Int"}, {Name: "tags", Type: "List<String>"}}},
			{Name: "Reservation", Fields: []nutria.HostField{{Name: "sku", Type: "String"}, {Name: "remaining", Type: "Int"}}},
		},
		Functions: []nutria.HostFunction{
			{Name: "Lookup", Params: []string{"String"}, Result: "Item", Effects: []string{"inventory.read"}, Call: w.lookup},
			{Name: "Reserve", Params: []string{"String", "Int"}, Result: "Reservation", Effects: []string{"inventory.write"}, Call: w.reserve},
		},
	}
}

func (w *warehouse) lookup(_ context.Context, args []any) nutria.HostResult {
	w.reads++
	return nutria.HostResult{Value: map[string]any{"sku": args[0], "onHand": w.stock, "tags": []any{"pantry"}}}
}

func (w *warehouse) reserve(ctx context.Context, args []any) nutria.HostResult {
	if ctx.Err() != nil {
		return nutria.HostResult{Code: "canceled"}
	}
	w.writes++
	quantity := args[1].(int64)
	if quantity <= 0 {
		return nutria.HostResult{Code: "invalid_quantity"}
	}
	if quantity > w.stock {
		return nutria.HostResult{Code: "out_of_stock"}
	}
	w.stock -= quantity
	return nutria.HostResult{Value: map[string]any{"sku": args[0], "remaining": w.stock}}
}

func options(w *warehouse, src string, out io.Writer, reserve bool) nutria.RunOptions {
	allowTEA := func(_ context.Context, args []any) bool { return args[0] == "TEA" }
	grants := map[string]nutria.HostGrant{"host/inventory.Lookup": allowTEA}
	if reserve {
		grants["host/inventory.Reserve"] = func(ctx context.Context, args []any) bool {
			return allowTEA(ctx, args) && args[1].(int64) > 0 && args[1].(int64) <= 4
		}
	}
	return nutria.RunOptions{Source: src, Stdout: out, HostModules: []nutria.HostModule{w.module()}, HostGrants: grants, HostCallLimit: 4}
}

func main() {
	ctx := context.Background()
	for _, allowWrite := range []bool{false, true} {
		w := &warehouse{stock: 3}
		var out bytes.Buffer
		opts := options(w, program, &out, allowWrite)
		signatures, err := nutria.CheckHost(ctx, opts)
		if err != nil || w.reads != 0 || w.writes != 0 {
			fmt.Fprintln(os.Stderr, "preflight failed", err)
			os.Exit(1)
		}
		fmt.Printf("write grant=%t; API: %s, %s\n", allowWrite, signatures[0].Effects, signatures[1].Effects)
		err = nutria.Run(ctx, opts)
		if got := err == nil; got != allowWrite {
			fmt.Fprintln(os.Stderr, "unexpected run outcome", err)
			os.Exit(1)
		}
		fmt.Print(out.String())
		if err != nil {
			fmt.Println("stopped:", err)
		}
		fmt.Printf("lookup calls=%d reserve calls=%d stock=%d\n", w.reads, w.writes, w.stock)
	}
}
