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
	printAt(s, 3, 3, tcell.ColorSilver, "Notary  "+l.latency["notary"]+"    Round trip · 1s refresh")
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

// A terminal cell has two by four Braille dots. Position a diamond on that
// finer grid so vertical movement stays visible even in a 24-row window.
func drawShip(s tcell.Screen, w, h, x, y int, color tcell.Color) {
	if !s.CanDisplay('⣿', false) || w < 40 || h < 15 {
		printAt(s, x*(w-1)/960, 5+y*(h-9)/540, color, "◆")
		return
	}
	dots := [2][4]rune{{1, 2, 4, 64}, {8, 16, 32, 128}}
	left, top := x*(2*w-4)/960, y*(4*(h-8)-5)/540
	var shape [2][2]rune
	for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {2, 1}, {0, 2}, {1, 2}, {2, 2}, {0, 3}, {1, 3}, {2, 3}, {1, 4}} {
		u, v := left%2+d[0], top%4+d[1]
		shape[v/4][u/2] |= dots[u%2][v%4]
	}
	for j, row := range shape {
		for i, mask := range row {
			if mask != 0 {
				s.SetContent(left/2+i, 5+top/4+j, 0x2800+mask, nil, tcell.StyleDefault.Foreground(color))
			}
		}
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
			drawShip(s, w, h, p.X, p.Y, color)
		} else {
			at(p.X, p.Y, color, ship)
		}
		printAt(s, p.Seat*12, h-2, color, fmt.Sprintf("%s P%d · %d", ship, p.Seat+1, p.Score))
	}
	printAt(s, 0, h-1, tcell.ColorSilver, "Arrows / WASD  Cruise    Space  Stop    Click  Aim    Esc  Quit")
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
	check, stop := context.WithCancel(ctx)
	defer stop()
	probe := func(id, url string, measure func(context.Context, string) (time.Duration, error)) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for check.Err() == nil {
			call, cancel := context.WithTimeout(check, 5*time.Second)
			d, err := measure(call, url)
			cancel()
			if err != nil {
				d = 0
			}
			select {
			case probes <- result{id, latency(d)}:
			case <-check.Done():
				return
			}
			select {
			case <-ticker.C:
			case <-check.Done():
				return
			}
		}
	}
	go probe("notary", cfg.BaseURL, client.Ping)
	go func() {
		call, cancel := context.WithTimeout(check, 10*time.Second)
		defer cancel()
		dir, _ := client.Directory(call, cfg.BaseURL)
		for _, e := range dir.Regions {
			if len(e.Sockets) != 0 {
				go probe(e.ID, client.SocketURL(cfg.BaseURL, e.Sockets[0]), client.Probe)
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
					printAt(s, 2, 2, tcell.ColorAquaMarine, "Joining regional server…    Esc  Cancel")
					s.Show()
					return true
				}
				l.selectKey(key.Rune())
			}
		}
	}
}

func play(parent context.Context, s tcell.Screen, events <-chan tcell.Event, cfg client.Config) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	timeout := time.AfterFunc(5*time.Minute, cancel)
	defer timeout.Stop()
	// Keep handling quit events while Connect retries a cold placement.
	type result struct {
		session *client.Session
		err     error
	}
	connected := make(chan result, 1)
	go func() {
		session, err := client.Connect(ctx, cfg)
		connected <- result{session, err}
	}()
	var link *client.Session
	for link == nil {
		select {
		case ev, open := <-events:
			key, ok := ev.(*tcell.EventKey)
			if !open || ok && (key.Key() == tcell.KeyEscape || key.Key() == tcell.KeyCtrlC) {
				cancel()
				<-connected
				return nil
			}
		case r := <-connected:
			if r.err != nil {
				return r.err
			}
			link = r.session
		}
	}
	defer link.Close()
	var b board
	var local prediction
	var screen display
	var retry time.Time
	var presented board
	var nextStep time.Time
	draw := time.NewTicker(time.Second / 60)
	defer draw.Stop()
	send := func(x, y int) error {
		x, y = game.Target(x, y)
		if local.seq != 0 && x == local.tx && y == local.ty {
			return nil
		}
		local.steer(x, y)
		retry = time.Now().Add(150 * time.Millisecond)
		return link.Input(local.seq, game.Point(local.tx, local.ty))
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
				if local.tick != 0 {
					var dx, dy int
					switch {
					case e.Key() == tcell.KeyLeft || e.Rune() == 'a':
						dx = -1
					case e.Key() == tcell.KeyRight || e.Rune() == 'd':
						dx = 1
					case e.Key() == tcell.KeyUp || e.Rune() == 'w':
						dy = -1
					case e.Key() == tcell.KeyDown || e.Rune() == 's':
						dy = 1
					case e.Rune() == ' ':
						// Brake at the predicted position.
					default:
						continue
					}
					// Drop key repeats that queued up during a slow terminal redraw.
					if time.Since(e.When()) > 150*time.Millisecond {
						continue
					}
					if err := send(course(&local, dx, dy)); err != nil {
						return err
					}
				}
			case *tcell.EventMouse:
				if local.tick != 0 && e.Buttons() == tcell.Button1 {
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
			for _, pilot := range b.Players {
				if pilot.ID == link.Player {
					local.reconcile(frame.Tick, frame.Ack, pilot.X, pilot.Y)
					break
				}
			}
			if s == nil {
				if local.seq == 0 {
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
			if local.seq > local.ack && now.After(retry) {
				retry = now.Add(150 * time.Millisecond)
				_ = link.Input(local.seq, game.Point(local.tx, local.ty))
			}
			if s != nil && local.tick != 0 {
				frame := presented
				// Round to the closest display interval. Timer jitter around
				// a step boundary would otherwise alternate short and long frames.
				const step = time.Second / 30
				cutoff := now.Add(step / 4)
				if !cutoff.Before(nextStep) {
					if cutoff.Sub(nextStep) > 2*step {
						nextStep = now
					}
					for !cutoff.Before(nextStep) {
						local.advance()
						nextStep = nextStep.Add(step)
					}
					next := screen.frame(b, link.Player, &local)
					frame = halfway(presented, next)
					presented = next
				}
				frame.draw(s, link.Room, link.Player, cfg.Protocol, link.Latency)
			}
		}
	}
}
