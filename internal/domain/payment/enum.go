package payment

type Status string

const (
	StatusPending  Status = "PENDING"
	StatusSuccess  Status = "SUCCESS"
	StatusFailed   Status = "FAILED"
	StatusRefunded Status = "REFUNDED"
)

type Method string

const (
	MethodSimulatedOnline Method = "SIMULATED_ONLINE"
	MethodCash            Method = "CASH"
)
