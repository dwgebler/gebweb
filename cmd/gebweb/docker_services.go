package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func composeDatabaseNamedURL(db, name string) string {
	switch db {
	case "postgres", "pgvector":
		return "postgres://${POSTGRES_USER:-app}:${POSTGRES_PASSWORD:-app}@db:5432/" + name + "?sslmode=disable"
	case "mysql":
		return "mysql://${MYSQL_USER:-app}:${MYSQL_PASSWORD:-app}@db:3306/" + name
	default:
		return "sqlite:///data/" + name + ".db"
	}
}

func composeEnvironment(opts dockerOptions) [][2]string {
	var env [][2]string
	if opts.config {
		env = append(env, [2]string{"DATABASE_URL", composeDatabaseURL(opts.db)})
	}
	s := opts.services
	for _, name := range s.connections() {
		env = append(env, [2]string{"DATABASE_" + strings.ToUpper(name) + "_URL", composeDatabaseNamedURL(opts.db, name)})
	}
	if s.on("redis") {
		env = append(env, [2]string{"REDIS_URL", "redis://redis:6379/0"})
	}
	switch s["broker"] {
	case "rabbitmq":
		env = append(env, [2]string{"MESSAGING_EVENTS_URL", "amqp://app:app@rabbitmq:5672/"})
	case "kafka":
		env = append(env, [2]string{"MESSAGING_EVENTS_URL", "kafka://kafka:29092"})
	case "stomp":
		env = append(env, [2]string{"MESSAGING_EVENTS_URL", "stomp://admin:admin@activemq:61613"})
	case "sqs":
		env = append(env, [2]string{"SQS_QUEUE_URL", "http://localstack:4566/000000000000/events"})
	}
	if s["mailer"] == "smtp" {
		env = append(env, [2]string{"MAILER_URL", "smtp://mailpit:1025?requireTLS=false"})
	}
	switch s["storage"] {
	case "file":
		env = append(env, [2]string{"STORAGE_URL", "file:/data/storage"})
	case "s3":
		env = append(env, [2]string{"STORAGE_URL", "s3://uploads?region=us-east-1&endpoint=http://minio:9000"})
	}
	return env
}

func composeDependencies(opts dockerOptions, hasDB bool) []string {
	var deps []string
	if hasDB {
		deps = append(deps, "db")
	}
	s := opts.services
	if s.on("redis") {
		deps = append(deps, "redis")
	}
	if b := s["broker"]; b != "" {
		deps = append(deps, map[string]string{"rabbitmq": "rabbitmq", "kafka": "kafka", "stomp": "activemq", "sqs": "localstack"}[b])
	}
	if s["mailer"] == "smtp" {
		deps = append(deps, "mailpit")
	}
	if s["storage"] == "s3" {
		deps = append(deps, "minio-init")
	}
	return deps
}

func composeAppBody(b io.Writer, opts dockerOptions, hasDB bool, port string) {
	env := composeEnvironment(opts)
	if port != "" {
		// Wins over env_file, so a host GEBWEB_PORT only picks the published port.
		env = append(env, [2]string{"GEBWEB_PORT", port})
	}
	if len(env) > 0 {
		fmt.Fprintln(b, "    environment:")
		for _, kv := range env {
			fmt.Fprintf(b, "      %s: %q\n", kv[0], kv[1])
		}
	}
	if deps := composeDependencies(opts, hasDB); len(deps) > 0 {
		fmt.Fprintln(b, "    depends_on:")
		for _, dep := range deps {
			cond := "service_healthy"
			if dep == "mailpit" {
				cond = "service_started"
			} else if dep == "minio-init" {
				cond = "service_completed_successfully"
			}
			fmt.Fprintf(b, "      %s:\n        condition: %s\n", dep, cond)
		}
	}
	var volumes []string
	if bindsData(opts) {
		volumes = append(volumes, "./var/data:/data")
	}
	if len(volumes) > 0 {
		fmt.Fprintln(b, "    volumes:")
		for _, v := range volumes {
			fmt.Fprintf(b, "      - %s\n", v)
		}
	}
}

func bindsData(opts dockerOptions) bool {
	return opts.db == "sqlite" || opts.services["storage"] == "file"
}

func composeDevServices(b io.Writer, opts dockerOptions) {
	s := opts.services
	if s.on("redis") {
		fmt.Fprint(b, "  redis:\n    image: redis:7\n    ports:\n      - \"6379:6379\"\n")
		healthcheck(b, `["CMD", "redis-cli", "ping"]`)
	}
	switch s["broker"] {
	case "rabbitmq":
		fmt.Fprint(b, "  rabbitmq:\n    image: rabbitmq:3-management\n    environment:\n      RABBITMQ_DEFAULT_USER: app\n      RABBITMQ_DEFAULT_PASS: app\n    ports:\n      - \"5672:5672\"\n      - \"15672:15672\"\n")
		healthcheck(b, `["CMD", "rabbitmq-diagnostics", "-q", "check_port_connectivity"]`)
	case "kafka":
		fmt.Fprint(b, "  kafka:\n    image: apache/kafka:3.8.0\n    environment:\n"+
			"      KAFKA_NODE_ID: 1\n"+
			"      KAFKA_PROCESS_ROLES: broker,controller\n"+
			"      KAFKA_CONTROLLER_QUORUM_VOTERS: 1@kafka:9093\n"+
			"      KAFKA_LISTENERS: INTERNAL://:29092,CONTROLLER://:9093,EXTERNAL://:9092\n"+
			"      KAFKA_ADVERTISED_LISTENERS: INTERNAL://kafka:29092,EXTERNAL://localhost:9092\n"+
			"      KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: INTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT,EXTERNAL:PLAINTEXT\n"+
			"      KAFKA_CONTROLLER_LISTENER_NAMES: CONTROLLER\n"+
			"      KAFKA_INTER_BROKER_LISTENER_NAME: INTERNAL\n"+
			"      KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: 1\n"+
			"      KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR: 1\n"+
			"      KAFKA_TRANSACTION_STATE_LOG_MIN_ISR: 1\n"+
			"    ports:\n      - \"9092:9092\"\n")
		healthcheck(b, `["CMD-SHELL", "/opt/kafka/bin/kafka-broker-api-versions.sh --bootstrap-server localhost:9092 > /dev/null"]`)
	case "stomp":
		fmt.Fprint(b, "  activemq:\n    image: apache/activemq-classic:6.1.2\n    ports:\n      - \"61613:61613\"\n      - \"8161:8161\"\n")
		healthcheck(b, `["CMD-SHELL", "bash -c 'exec 3<>/dev/tcp/127.0.0.1/61613'"]`)
	case "sqs":
		fmt.Fprint(b, "  localstack:\n    image: localstack/localstack:3\n    environment:\n      SERVICES: sqs\n    ports:\n      - \"4566:4566\"\n    volumes:\n      - ./docker/localstack:/etc/localstack/init/ready.d:ro\n")
		healthcheck(b, `["CMD-SHELL", "curl -fs localhost:4566/_localstack/init/ready | grep -q '\"completed\": true'"]`)
	}
	if s["mailer"] == "smtp" {
		fmt.Fprint(b, "  mailpit:\n    image: axllent/mailpit\n    ports:\n      - \"1025:1025\"\n      - \"8025:8025\"\n")
	}
	if s["storage"] == "s3" {
		fmt.Fprint(b, "  minio:\n    image: minio/minio\n    command: [\"server\", \"/data\", \"--console-address\", \":9001\"]\n    environment:\n"+
			"      MINIO_ROOT_USER: ${AWS_ACCESS_KEY_ID:-devaccess}\n"+
			"      MINIO_ROOT_PASSWORD: ${AWS_SECRET_ACCESS_KEY:-devsecret123}\n"+
			"    ports:\n      - \"9000:9000\"\n      - \"9001:9001\"\n    volumes:\n      - objects:/data\n")
		fmt.Fprint(b, "  minio-init:\n    image: minio/mc\n    depends_on:\n      - minio\n    entrypoint: >\n"+
			"      sh -c \"until mc alias set local http://minio:9000 $${MINIO_USER} $${MINIO_PASSWORD}; do sleep 1; done;\n"+
			"      mc mb --ignore-existing local/uploads\"\n"+
			"    environment:\n"+
			"      MINIO_USER: ${AWS_ACCESS_KEY_ID:-devaccess}\n"+
			"      MINIO_PASSWORD: ${AWS_SECRET_ACCESS_KEY:-devsecret123}\n")
	}
}

// healthcheck lets dependents wait until the service accepts connections, not just until it starts.
func healthcheck(b io.Writer, test string) {
	fmt.Fprintf(b, "    healthcheck:\n      test: %s\n      interval: 5s\n      timeout: 5s\n      retries: 30\n", test)
}

func writeDockerInitFiles(opts dockerOptions) error {
	s := opts.services
	files := map[string]string{}
	modes := map[string]os.FileMode{}
	if names := s.connections(); len(names) > 0 && opts.db != "sqlite" {
		var sql strings.Builder
		sql.WriteString("-- Creates the named connections' databases on the first start of the db service.\n")
		for _, name := range names {
			if opts.db == "mysql" {
				fmt.Fprintf(&sql, "CREATE DATABASE IF NOT EXISTS %s;\nGRANT ALL PRIVILEGES ON %s.* TO 'app'@'%%';\n", name, name)
			} else {
				fmt.Fprintf(&sql, "CREATE DATABASE %s;\n", name)
			}
		}
		files["docker/initdb/01-databases.sql"] = sql.String()
	}
	if s["broker"] == "sqs" {
		files["docker/localstack/create-queue.sh"] = "#!/bin/sh\nawslocal sqs create-queue --queue-name events\n"
		modes["docker/localstack/create-queue.sh"] = 0o755
	}
	for path, content := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		mode := modes[path]
		if mode == 0 {
			mode = 0o644
		}
		if err := writeGeneratedMode(path, content, opts.force, mode); err != nil {
			return err
		}
	}
	return nil
}
