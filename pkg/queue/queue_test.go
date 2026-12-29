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
