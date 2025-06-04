run:
	go run main.go

env-up:
	docker compose up

env-down:
	docker compose down --volumes

ollama:
	env OLLAMA_CONTEXT_LENGTH=8192 ollama serve

mongosh:
	mongosh mongodb://127.0.0.1:27017/github

.PHONY: ollama
