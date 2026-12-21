package retry

import "context"

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}

type metrics interface {
	RetryAttempt(ctx context.Context, operation, outcome string)
}
