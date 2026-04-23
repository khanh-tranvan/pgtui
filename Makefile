APP := pgtui
CACHE_DIR := $(CURDIR)/.cache
export GOCACHE := $(CACHE_DIR)/go-build
export GOMODCACHE := $(CACHE_DIR)/go-mod

.PHONY: build run test clean

build:
	mkdir -p "$(GOCACHE)" "$(GOMODCACHE)"
	go build -o $(APP) ./

run: build
	./$(APP)

test:
	mkdir -p "$(GOCACHE)" "$(GOMODCACHE)"
	go test ./...

clean:
	rm -rf "$(APP)" "$(CACHE_DIR)"
