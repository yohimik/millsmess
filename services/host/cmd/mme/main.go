// Command mme starts stock Inspector and Socket images without linking a game.
package main

import (
	"github.com/staringfun/millsmess/services/engine"
	"github.com/staringfun/millsmess/services/host"
)

func main() { host.Main(engine.Module{}) }
