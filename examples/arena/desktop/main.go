// Star Skiff terminal client. No browser, JavaScript runtime or graphics driver required.
package main

import (
	"context"

	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	client "github.com/yohimik/millsmess/clients/go"
	"github.com/yohimik/millsmess/examples/arena/game"
)

const site = "https://arena.millsmess.dev"

type board game.Board
type lobby struct {
	region   string
	protocol client.Protocol
	latency  map[string]string
}

func protocols() []client.Protocol {
	return []client.Protocol{client.WebSocket, client.TCP, client.UDP, client.OrderedRTC, client.UnorderedRTC}
}
func latency(d time.Duration) string {
	if d <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}
func printAt(screen tcell.Screen, x, y int, color tcell.Color, text string) {
	for _, r := range text {
		screen.SetContent(x, y, r, nil, tcell.StyleDefault.Foreground(color))
		x++
	}
}
func (l *lobby) menu(s tcell.Screen) {
	s.Clear()
	printAt(s, 3, 1, tcell.ColorAquaMarine, "✦  STAR SKIFF    /    ORBITAL ARENA")
	printAt(s, 3, 3, tcell.ColorSilver, "Notary  "+l.latency["notary"])
	for i, region := range []string{"us", "eu"} {
		color := tcell.ColorGray
		if region == l.region {
			color = tcell.ColorAquaMarine
		}
		printAt(s, 3+22*i, 5, color, fmt.Sprintf("[%s] %s  %s", strings.ToUpper(region[:1]), strings.ToUpper(region), l.latency[region]))
	}
	for i, mode := range protocols() {
		color := tcell.ColorGray
		if mode == l.protocol {
			color = tcell.ColorGold
		}
		printAt(s, 3, 8+i, color, fmt.Sprintf("[%d] %s", i+1, mode))
	}
	printAt(s, 3, 15, tcell.ColorWhite, "Enter  Join game      Esc  Quit")
	s.Show()
}
func (l *lobby) selectKey(k rune) {
	switch k {
	case 'u', 'U':
		l.region = "us"
	case 'e', 'E':
		l.region = "eu"
	case '1', '2', '3', '4', '5':
		l.protocol = protocols()[k-'1']
	}
}
func (b *board) draw(s tcell.Screen, room, me string, mode client.Protocol, ping func(client.Protocol) time.Duration) {
	w, h := s.Size()
	s.Clear()
	printAt(s, 1, 0, tcell.ColorAquaMarine, "✦ STAR SKIFF   "+room+"   "+b.Node+"   "+string(mode))
	for i, m := range protocols() {
		color := tcell.ColorSilver
		if m == mode {
			color = tcell.ColorGold
		}
		printAt(s, 1+(i%3)*25, 2+i/3, color, fmt.Sprintf("%s %s", m, latency(ping(m))))
	}
	for x := 0; x < w; x++ {
		for _, y := range []int{4, h - 3} {
			printAt(s, x, y, tcell.ColorDarkSlateGray, "─")
		}
	}
	at := func(x, y int, color tcell.Color, text string) { printAt(s, x*(w-1)/960, 5+y*(h-9)/540, color, text) }
	for _, pos := range b.Stars {
		at(pos[0], pos[1], tcell.ColorGold, "✦")
	}
	for _, p := range b.Players {
		color, ship := tcell.ColorLightSkyBlue, "▲"
		if p.ID == me {
			color, ship = tcell.ColorAquaMarine, "◆"
		}
		at(p.X, p.Y, color, ship)
		printAt(s, p.Seat*12, h-2, color, fmt.Sprintf("%s P%d · %d", ship, p.Seat+1, p.Score))
	}
	printAt(s, 0, h-1, tcell.ColorSilver, "Arrows / WASD  Steer    Click  Set course    Esc  Quit")
	s.Show()
}

func main() {
	if err := command(os.Args[1:], tcell.NewScreen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func command(args []string, newScreen func() (tcell.Screen, error)) error {
	flags := flag.NewFlagSet("arena", flag.ContinueOnError)

	base := flags.String("server", site, "Notary origin")
	region := flags.String("region", "us", "us or eu")
	mode := flags.String("protocol", "udp", "websocket, tcp, udp, webrtc-ordered, webrtc-unordered")
	room := flags.String("room", "", "join a room by ID")
	socket := flags.String("socket", "", "override the regional Socket URL for local Compose")
	smoke := flags.Bool("smoke", false, "verify input, state and ping without a terminal")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cfg := client.Config{BaseURL: *base, Region: *region, Protocol: client.Protocol(*mode), Room: *room, SocketURL: *socket, GameID: "skiff", MaxPlayers: 6, Compare: true, Compact: true}
	return run(cfg, *smoke, newScreen)
}

func run(cfg client.Config, smoke bool, newScreen func() (tcell.Screen, error)) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var screen tcell.Screen
	events := make(chan tcell.Event, 32)
	if !smoke {
		s, err := newScreen()
		if err != nil {
			return err
		}
		if err = s.Init(); err != nil {
			return err
		}
		screen = s
		defer s.Fini()
		defer cancel()
		s.EnableMouse()
		go s.ChannelEvents(events, ctx.Done())
		if !choose(ctx, s, events, &cfg) {
			return nil
		}
	}
	if smoke {
		fmt.Println("Connecting", cfg.Region, cfg.Protocol)
	}
	return play(ctx, screen, events, cfg)
}

func choose(ctx context.Context, s tcell.Screen, events <-chan tcell.Event, cfg *client.Config) bool {
	l := lobby{cfg.Region, cfg.Protocol, map[string]string{}}
	type result struct{ region, value string }
	probes := make(chan result, 3)
	go func() {
		check, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		d, _ := client.Ping(check, cfg.BaseURL)
		probes <- result{"notary", latency(d)}
		dir, _ := client.Directory(check, cfg.BaseURL)
		for _, e := range dir.Regions {
			if len(e.Sockets) == 0 {
				continue
			}
			url := client.SocketURL(cfg.BaseURL, e.Sockets[0])
			d, err := client.Probe(check, url)
			if err != nil {
				d = 0
			}
			select {
			case probes <- result{e.ID, latency(d)}:
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		l.menu(s)
		select {
		case p := <-probes:
			l.latency[p.region] = p.value
		case event, open := <-events:
			if !open {
				return false
			}
			if key, ok := event.(*tcell.EventKey); ok {
				switch key.Key() {
				case tcell.KeyEscape, tcell.KeyCtrlC:
					return false
				case tcell.KeyEnter:
					cfg.Region, cfg.Protocol = l.region, l.protocol
					s.Clear()
					printAt(s, 2, 2, tcell.ColorAquaMarine, "Joining regional server…")
					s.Show()
					return true
				}
				l.selectKey(key.Rune())
			}
		}
	}
}

// The terminal client links the same Go step as the browser's Wasm build.
func (b *board) predict(player string, x, y int) {
	for i := range b.Players {
		p := &b.Players[i]
		if p.ID == player {
			p.X, p.Y = game.Step(p.X, p.Y, x, y)
			return
		}
	}
}

func play(parent context.Context, s tcell.Screen, events <-chan tcell.Event, cfg client.Config) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	timeout := time.AfterFunc(180*time.Second, cancel)
	defer timeout.Stop()
	link, err := client.Connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer link.Close()
	var b board
	var seq, ack uint32
	var tx, ty int
	var retry time.Time
	draw := time.NewTicker(time.Second / 30)
	defer draw.Stop()
	send := func(x, y int) error {
		tx, ty = game.Target(x, y)
		seq++
		retry = time.Now().Add(150 * time.Millisecond)
		return link.Input(seq, game.Point(tx, ty))
	}
	for {
		select {
		case <-link.Done():
			return fmt.Errorf("session ended")
		case ev, open := <-events:
			if !open {
				return nil
			}
			switch e := ev.(type) {
			case *tcell.EventKey:
				if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyCtrlC {
					return nil
				}
				for _, p := range b.Players {
					if p.ID != link.Player {
						continue
					}
					x, y := p.X, p.Y
					switch {
					case e.Key() == tcell.KeyLeft || e.Rune() == 'a':
						x -= 55
					case e.Key() == tcell.KeyRight || e.Rune() == 'd':
						x += 55
					case e.Key() == tcell.KeyUp || e.Rune() == 'w':
						y -= 55
					case e.Key() == tcell.KeyDown || e.Rune() == 's':
						y += 55
					default:
						continue
					}
					if err := send(x, y); err != nil {
						return err
					}
				}
			case *tcell.EventMouse:
				if e.Buttons() == tcell.Button1 {
					x, y := e.Position()
					w, h := s.Size()
					if err := send(x*960/max(1, w-1), (y-5)*540/max(1, h-9)); err != nil {
						return err
					}
				}
			}
		case frame := <-link.Updates:
			view, ok := game.Unpack(frame.Payload)
			if !ok {
				return fmt.Errorf("invalid board")
			}
			b = board(view)
			ack = frame.Ack
			if s == nil {
				if seq == 0 {
					if err := send(90, 90); err != nil {
						return err
					}
				}
				if frame.Ack > 0 && link.Latency(cfg.Protocol) > 0 {
					fmt.Println(b.Node, cfg.Protocol, link.Room, "input acknowledged", latency(link.Latency(cfg.Protocol)))
					return nil
				}
				continue
			}
			timeout.Stop()
		case now := <-draw.C:
			if seq > ack && now.After(retry) {
				retry = now.Add(150 * time.Millisecond)
				_ = link.Input(seq, game.Point(tx, ty))
			}
			if seq > 0 {
				b.predict(link.Player, tx, ty)
			}
			if s == nil {
				continue
			}
		}
		b.draw(s, link.Room, link.Player, cfg.Protocol, link.Latency)
	}
}
