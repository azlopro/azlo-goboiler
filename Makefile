.PHONY: setup up down clean test

setup:
	@test -f .env || { cp .env.example .env && echo "Created .env. Set APP_SECRET in it."; }
	@./scripts/generate-certs.sh

up:
	podman-compose up -d --build

down:
	podman-compose down

# Also deletes the database and all other data
clean:
	podman-compose down -v --remove-orphans

test:
	@./scripts/test.sh
