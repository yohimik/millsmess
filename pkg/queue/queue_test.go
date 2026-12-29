package queue

import "testing"

func TestDeploymentNamespace(t *testing.T) {
	t.Setenv("MILLSMESS_NAMESPACE", "arena")
	cfg := FromEnv()
	if cfg.Topic("us") != "arena.mme.us.engine.node-1" || cfg.Group("eu") != "arena-eu" {
		t.Fatal("wrong deployment")
	}
	if (Config{}).Group("us") != "stare-us" || (Config{}).Topic("eu") != Topic("eu") {
		t.Fatal("default changed")
	}
}

func TestSeparateInboxes(t *testing.T) {
	cfg := Config{Namespace: "arena", Node: 2}
	if cfg.Topic("us") != "arena.mme.us.engine.node-2" || cfg.Group("us") != "arena-us-2" {
		t.Fatal(cfg)
	}
}

func TestPublisherOnly(t *testing.T) {
	t.Setenv("PUBSUB_EMULATOR_HOST", "localhost:12345")
	cfg := Config{Driver: "pubsub", Project: "test"}
	q, err := cfg.OpenPublisher(t.Context(), "recordings")
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if err := q.Consume(t.Context(), nil); err == nil {
		t.Fatal("unexpected subscription")
	}
	if _, err := (Config{}).OpenPublisher(t.Context(), "recordings"); err == nil {
		t.Fatal("missing Kafka broker")
	}
}
