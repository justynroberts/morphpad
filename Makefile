BIN := morphpad

build:
	go build -o $(BIN) .

test:
	go test ./...

# Daemon against the terminal simulator (run `make sim` in another tab first)
run-sim: build
	./$(BIN) -config morphpad.json -port tcp:127.0.0.1:7791

sim: build
	./$(BIN) sim

run: build
	./$(BIN) -config morphpad.json

flash-cyd:
	cd firmware && pio run -e cyd2432s028 -t upload

flash-guition:
	cd firmware && pio run -e guition4848s040 -t upload

# Rebuild the web editor. Its output (editor/dist) is committed and embedded in
# the binary, so plain `make build` never needs Node.
editor:
	cd editor && npm install && npm test && npm run build

.PHONY: build test run run-sim sim flash-cyd flash-guition editor
