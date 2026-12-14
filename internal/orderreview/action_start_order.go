package orderreview

// startOrder inicia la orden: `PUT /order/{orderId}` con `{"state":2}` solo desde state 1.
// Una orden ya iniciada, finalizada o cerrada (2, 3 o 6) queda alreadyApplied sin degradarla.
func init() {
	Register(transition{
		actionInfo: actionInfo{name: "startOrder", needsOrderID: true, finalStep: "start", writes: 1},
		step:       "start", contract: "start", from: 1, reached: []float64{2, 3, 6}, target: 2, watchClose: true,
	})
}
