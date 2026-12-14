package orderreview

// closeOrder cierra administrativamente la orden: `PUT /order/{orderId}` con `{"state":6}` solo
// desde state 3. Solo state 6 acredita el cierre: `close=true` por sí solo no lo hace. Exige un
// lote y una aprobación propios (regla de lote en batch.go) y un contrato schemaVersion 1.3.
func init() {
	Register(transition{
		actionInfo: actionInfo{name: "closeOrder", needsOrderID: true, finalStep: "close", writes: 1},
		step:       "close", contract: "close", from: 3, reached: []float64{6}, target: 6,
	})
}
