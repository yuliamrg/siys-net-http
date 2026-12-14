package orderreview

// finalizeOrder finaliza la orden: `PUT /order/{orderId}` con `{"state":3}` solo desde state 2.
// Una orden finalizada o cerrada (3 o 6) queda alreadyApplied sin degradarla. Debe ser la
// última mutación del lote (regla de lote en batch.go).
func init() {
	Register(transition{
		actionInfo: actionInfo{name: "finalizeOrder", needsOrderID: true, finalStep: "finalize", writes: 1},
		step:       "finalize", contract: "update", from: 2, reached: []float64{3, 6}, target: 3, watchClose: true,
	})
}
