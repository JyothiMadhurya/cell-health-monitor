.PHONY: run test build docker

# Start the monitor and open http://localhost:8080
run:
	go run ./cmd/monitor

# Run every test with the race detector
test:
	go test -race -cover ./...

# Build the binary into ./bin
build:
	go build -o bin/monitor ./cmd/monitor

# Build and run the Docker image
docker:
	docker build -t cell-health-monitor .
	docker run --rm -p 8080:8080 cell-health-monitor
