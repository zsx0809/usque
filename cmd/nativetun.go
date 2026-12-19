package cmd

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Diniboy1123/usque/api"
	"github.com/Diniboy1123/usque/config"
	"github.com/Diniboy1123/usque/internal"
	"github.com/spf13/cobra"
)

type tunDevice struct {
	name     string
	mtu      int
	iproute2 bool
	ipv4     bool
	ipv6     bool
	persist  bool
}

var nativeTunCmd = &cobra.Command{
	Use:   "nativetun",
	Short: "Expose Warp as a native TUN device",
	Long:  longDescription,
	Run: func(cmd *cobra.Command, args []string) {
		if !config.ConfigLoaded {
			cmd.Println("Config not loaded. Please register first.")
			return
		}

		sni, err := cmd.Flags().GetString("sni-address")
		if err != nil {
			cmd.Printf("Failed to get SNI address: %v\n", err)
			return
		}

		privKey, err := config.AppConfig.GetEcPrivateKey()
		if err != nil {
			cmd.Printf("Failed to get private key: %v\n", err)
			return
		}
		peerPubKey, err := config.AppConfig.GetEcEndpointPublicKey()
		if err != nil {
			cmd.Printf("Failed to get public key: %v\n", err)
			return
		}

		cert, err := internal.GenerateCert(privKey, &privKey.PublicKey)
		if err != nil {
			cmd.Printf("Failed to generate cert: %v\n", err)
			return
		}

		insecure, err := cmd.Flags().GetBool("insecure")
		if err != nil {
			cmd.Printf("Failed to get insecure flag: %v\n", err)
			return
		}

		tlsConfig, err := api.PrepareTlsConfig(privKey, peerPubKey, cert, sni, insecure)
		if err != nil {
			cmd.Printf("Failed to prepare TLS config: %v\n", err)
			return
		}

		keepalivePeriod, err := cmd.Flags().GetDuration("keepalive-period")
		if err != nil {
			cmd.Printf("Failed to get keepalive period: %v\n", err)
			return
		}
		initialPacketSize, err := cmd.Flags().GetUint16("initial-packet-size")
		if err != nil {
			cmd.Printf("Failed to get initial packet size: %v\n", err)
			return
		}

		connectPort, err := cmd.Flags().GetInt("connect-port")
		if err != nil {
			cmd.Printf("Failed to get connect port: %v\n", err)
			return
		}

		useHTTP2, err := cmd.Flags().GetBool("http2")
		if err != nil {
			cmd.Printf("Failed to get HTTP/2 flag: %v\n", err)
			return
		}

		useIPv6, err := cmd.Flags().GetBool("ipv6")
		if err != nil {
			cmd.Printf("Failed to get ipv6 flag: %v\n", err)
			return
		}

		endpoint, err := config.SelectEndpointFromConfig(useHTTP2, useIPv6, connectPort)
		if err != nil {
			cmd.Printf("Failed to select endpoint: %v\n", err)
			return
		}

		// 【IPv6 优先，IPv4 兜底】--ipv6 选中的是主端点；v4 端点作为
		// FallbackEndpoints 排在后面。主端点连不上时自动退到 v4，下一轮
		// 重连仍先试主端点，恢复后自动切回。
		var fallbackEndpoints []net.Addr
		if useIPv6 {
			if v4ep, ferr := config.SelectEndpointFromConfig(useHTTP2, false, connectPort); ferr == nil {
				fallbackEndpoints = append(fallbackEndpoints, v4ep)
			} else {
				log.Printf("IPv4 fallback endpoint unavailable: %v", ferr)
			}
		}

		if insecure {
			config.WarnInsecure()
		}

		if useHTTP2 {
			config.LogHTTP2Endpoint(endpoint)
		}

		tunnelIPv4, err := cmd.Flags().GetBool("no-tunnel-ipv4")
		if err != nil {
			cmd.Printf("Failed to get no tunnel IPv4: %v\n", err)
			return
		}

		tunnelIPv6, err := cmd.Flags().GetBool("no-tunnel-ipv6")
		if err != nil {
			cmd.Printf("Failed to get no tunnel IPv6: %v\n", err)
			return
		}

		mtu, err := cmd.Flags().GetInt("mtu")
		if err != nil {
			cmd.Printf("Failed to get MTU: %v\n", err)
			return
		}
		if mtu != 1280 {
			log.Println("Warning: MTU is not the default 1280. This is not supported. Packet loss and other issues may occur.")
		}

		setIproute2, err := cmd.Flags().GetBool("no-iproute2")
		if err != nil {
			cmd.Printf("Failed to get no set address: %v\n", err)
			return
		}

		reconnectDelay, err := cmd.Flags().GetDuration("reconnect-delay")
		if err != nil {
			cmd.Printf("Failed to get reconnect delay: %v\n", err)
			return
		}

		alwaysReconnect, err := cmd.Flags().GetBool("always-reconnect")
		if err != nil {
			cmd.Printf("Failed to get always-reconnect flag: %v\n", err)
			return
		}

		interfaceName, err := cmd.Flags().GetString("interface-name")
		if err != nil {
			cmd.Printf("Failed to get interface name: %v\n", err)
			return
		}

		if interfaceName != "" {
			err = internal.CheckIfname(interfaceName)
			if err != nil {
				log.Printf("Invalid interface name: %v", err)
				return
			}
		}

		persist, err := cmd.Flags().GetBool("persist")
		if err != nil {
			cmd.Printf("Failed to get persist flag: %v\n", err)
			return
		}

		dnsRewrite, err := cmd.Flags().GetBool("dns-rewrite")
		if err != nil {
			cmd.Printf("Failed to get dns-rewrite flag: %v\n", err)
			return
		}

		routeTable, err := cmd.Flags().GetInt("route-table")
		if err != nil {
			cmd.Printf("Failed to get route-table flag: %v\n", err)
			return
		}

		mark, err := cmd.Flags().GetUint32("mark")
		if err != nil {
			cmd.Printf("Failed to get mark flag: %v\n", err)
			return
		}

		sockBuf, err := cmd.Flags().GetInt("sock-buf")
		if err != nil {
			cmd.Printf("Failed to get sock-buf flag: %v\n", err)
			return
		}
		if sockBuf > 0 {
			internal.SockBuf = sockBuf
		}

		onConnect, err := cmd.Flags().GetString("on-connect")
		if err != nil {
			cmd.Printf("Failed to get on-connect flag: %v\n", err)
			return
		}

		onDisconnect, err := cmd.Flags().GetString("on-disconnect")
		if err != nil {
			cmd.Printf("Failed to get on-disconnect flag: %v\n", err)
			return
		}

		t := &tunDevice{
			name:     interfaceName,
			mtu:      mtu,
			iproute2: !setIproute2,
			ipv4:     !tunnelIPv4,
			ipv6:     !tunnelIPv6,
			persist:  persist,
		}

		dev, err := t.create()
		if err != nil {
			log.Println("Are you root/administrator? TUN device creation usually requires elevated privileges.")
			log.Fatalf("Failed to create TUN device: %v", err)
		}

		log.Printf("Created TUN device: %s", t.name)

		// 【停机卡适配】把系统流量导进 TUN，同时用 SO_MARK 让 usque 自己的
		// 隧道连接走物理网卡 —— 这是全链路唯一的自回环防线。
		if routeTable != 0 {
			if mark == 0 {
				log.Fatalf("route table %d requires --mark (otherwise the tunnel loops into itself)", routeTable)
			}
			internal.Mark = mark
			// 【物理表按协议族分别探测】主端点可能是 v6，那 PhysicalTableFor
			// 拿到的是 v6 的物理表；v4 的表要另探一次。两族各一条 mark 规则，
			// 少一条就会让那一族的隧道连接被捕获规则卷进 TUN（自回环）。
			var physTableV4, physTableV6 int
			for _, ep := range append([]net.Addr{endpoint}, fallbackEndpoints...) {
				ip := endpointIPOf(ep)
				if ip == nil {
					continue
				}
				if ip.To4() != nil {
					if physTableV4 == 0 {
						physTableV4 = internal.PhysicalTableFor(ip)
					}
				} else if physTableV6 == 0 {
					physTableV6 = internal.PhysicalTableFor(ip)
				}
			}
			// 兜底：某族的主端点没探到表（例如只配了 v4 端点），拿 config 里
			// 该族的端点地址再探一次；仍探不到就当那一族没有物理路由。
			if physTableV4 == 0 {
				if v4 := net.ParseIP(config.AppConfig.EndpointV4); v4 != nil {
					physTableV4 = internal.PhysicalTableFor(v4)
				}
			}
			if physTableV6 == 0 {
				if v6 := net.ParseIP(config.AppConfig.EndpointV6); v6 != nil {
					physTableV6 = internal.PhysicalTableFor(v6)
				}
			}
			if physTableV4 == 0 {
				log.Fatalf("cannot resolve the IPv4 physical routing table; is the network up?")
			}
			cfg := internal.PolicyRoutingConfig{
				Table:       routeTable,
				Mark:        mark,
				MarkTableV4: physTableV4,
				MarkTableV6: physTableV6,
				CaptureV6:   t.ipv6,
			}
			if err := internal.ApplyPolicyRouting(cfg, t.name); err != nil {
				log.Fatalf("Failed to install policy routing: %v", err)
			}
			log.Printf("Policy routing installed: mark=0x%x → v4 table %d / v6 table %d (physical), capture → table %d (dev %s)",
				mark, physTableV4, physTableV6, routeTable, t.name)

			// 退出时把规则撤掉：进程被 kill -9 时没机会跑，所以模块侧还需要
			// 一条同等的清理（见 KSU 脚本）。
			sigc := make(chan os.Signal, 1)
			signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM)
			go func() {
				<-sigc
				internal.RemovePolicyRouting(cfg)
				os.Exit(0)
			}()
		}

		hookEnv := map[string]string{
			"USQUE_MODE":  "nativetun",
			"USQUE_IFACE": t.name,
			"USQUE_IPV4":  config.AppConfig.IPv4,
			"USQUE_IPV6":  config.AppConfig.IPv6,
		}

		go api.MaintainTunnel(context.Background(), api.MaintainTunnelConfig{
			TLSConfig:         tlsConfig,
			KeepalivePeriod:   keepalivePeriod,
			InitialPacketSize: initialPacketSize,
			Endpoint:          endpoint,
			FallbackEndpoints: fallbackEndpoints,
			Device:            dev,
			MTU:               mtu,
			ReconnectDelay:    reconnectDelay,
			AlwaysReconnect:   alwaysReconnect,
			UseHTTP2:          useHTTP2,
			DNSRewrite:        dnsRewrite,
			OnConnect:         onConnect,
			OnDisconnect:      onDisconnect,
			HookEnv:           hookEnv,
		})

		log.Println("Tunnel established, you may now set up routing and DNS")

		select {}
	},
}

func init() {
	nativeTunCmd.Flags().IntP("connect-port", "P", 443, "Used port for MASQUE connection")
	nativeTunCmd.Flags().BoolP("ipv6", "6", false, "Use IPv6 for MASQUE connection")
	nativeTunCmd.Flags().BoolP("no-tunnel-ipv4", "F", false, "Disable IPv4 inside the MASQUE tunnel")
	nativeTunCmd.Flags().BoolP("no-tunnel-ipv6", "S", false, "Disable IPv6 inside the MASQUE tunnel")
	nativeTunCmd.Flags().StringP("sni-address", "s", internal.ConnectSNI, "SNI address to use for MASQUE connection")
	nativeTunCmd.Flags().DurationP("keepalive-period", "k", 30*time.Second, "Keepalive period for MASQUE connection")
	nativeTunCmd.Flags().IntP("mtu", "m", 1280, "MTU for MASQUE connection")
	nativeTunCmd.Flags().Uint16P("initial-packet-size", "i", 0, "Initial (minimum) QUIC packet size for MASQUE connection; values below 1350 are raised to 1350. PMTU discovery stays enabled")
	nativeTunCmd.Flags().BoolP("no-iproute2", "I", false, "Linux only: Do not set up IP addresses and do not set the link up")
	nativeTunCmd.Flags().DurationP("reconnect-delay", "r", 1*time.Second, "Delay between reconnect attempts")
	nativeTunCmd.Flags().Bool("always-reconnect", false, "Always reconnect after tunnel loss, even when idle")
	nativeTunCmd.Flags().Bool("http2", false, "Use HTTP/2 over TCP+TLS instead of HTTP/3 over QUIC."+config.EndpointHelpSuffixH2)
	nativeTunCmd.Flags().Bool("insecure", false, "Disable endpoint certificate pinning and trust any certificate")
	nativeTunCmd.Flags().StringP("interface-name", "n", "", "Custom interface name for the TUN interface")
	nativeTunCmd.Flags().Bool("persist", false, "Linux only: Keep the TUN interface after exit")
	nativeTunCmd.Flags().String("on-connect", "", "Path to an executable to run after each successful tunnel connect (no args; context via USQUE_* env vars)")
	nativeTunCmd.Flags().String("on-disconnect", "", "Path to an executable to run after each tunnel disconnect (no args; context via USQUE_* env vars)")
	nativeTunCmd.Flags().Int("route-table", 0, "Routing table to install for the TUN default route (0 = do not touch routing)")
	nativeTunCmd.Flags().Bool("dns-rewrite", false, "Rewrite UDP/53 queries to 1.1.1.1 inside the tunnel (needed when the system DNS is an unreachable carrier-internal address)")
	nativeTunCmd.Flags().Uint32("mark", 0, "Socket fwmark for usque's own outbound sockets (required when --route-table is set)")
	nativeTunCmd.Flags().Int("sock-buf", 0, "SO_RCVBUF/SO_SNDBUF size in bytes for usque's own outbound sockets (0 = kernel default)")
	rootCmd.AddCommand(nativeTunCmd)
}

// endpointIPOf extracts the IP from an endpoint address.
func endpointIPOf(addr net.Addr) net.IP {
	switch a := addr.(type) {
	case *net.TCPAddr:
		return a.IP
	case *net.UDPAddr:
		return a.IP
	}
	return nil
}
