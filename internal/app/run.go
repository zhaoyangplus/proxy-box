// Package app wires together the desktop, browser and server hosts and their shared API.
package app

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"proxy-box/internal/brand"
	"proxy-box/internal/detector"
	"proxy-box/internal/diagnostics"
	"proxy-box/internal/tunservice"
	"proxy-box/internal/updater"
)

// Run parses command-line flags and starts the requested host.
func Run(version, defaultMode string) {
	launchTarget := flag.String("launch", "", "Launch cursor, antigravity, or codex through the builtin proxy")
	selfTest := flag.Bool("self-test", false, "Run non-destructive self-test JSON output and exit")
	selfTestNetwork := flag.Bool("self-test-network", false, "Allow outbound diagnostics when running --self-test in the privacy profile")
	optimizeNow := flag.Bool("optimize", false, "Run optimal compliant node selection and print JSON result")
	showVersion := flag.Bool("version", false, "Print "+brand.Current().AppName+" version and exit")
	restarted := flag.Bool("restarted", false, "Internal flag indicating process was restarted after self-update")
	server := flag.Bool("server", defaultMode == "server", "Run the headless web management server")
	var options serverOptions
	flag.StringVar(&options.listen, "listen", defaultServerListen(), "Server management IP:port (loopback :0 chooses a free port)")
	flag.StringVar(&options.origin, "origin", "", "External HTTPS origin for a reverse proxy or custom hostname")
	flag.StringVar(&options.cert, "tls-cert", "", "Server TLS certificate chain in PEM format")
	flag.StringVar(&options.key, "tls-key", "", "Server TLS private key in PEM format")
	flag.StringVar(&options.passwordFile, "password-file", "", "Read the server administrator password from a file")
	webMode := flag.Bool("web", false, "Open the UI in the system browser instead of a native window")
	tunService := flag.Bool("tun-service", false, "Run the privileged TUN helper")
	serviceInstall := flag.Bool("service-install", false, "Install the TUN helper")
	serviceUninstall := flag.Bool("service-uninstall", false, "Remove the TUN helper")
	serviceCore := flag.String("service-core", "", "Core directory for the TUN helper")
	flag.Parse()

	if *tunService || *serviceInstall || *serviceUninstall {
		os.Exit(runTunCommand(*tunService, *serviceInstall, *serviceUninstall, *serviceCore))
	}

	if takeEarlyCLI(os.Stdout, version, *showVersion, *selfTest, updater.CleanupOldBinary, func() { runSelfTest(!brand.Stealth() || *selfTestNetwork) }) {
		return
	}

	if *optimizeNow {
		snap := detector.DetectAll()
		res, err := detector.OptimizeClientNode(snap.ActiveClient)
		if err != nil {
			fmt.Println("ERR:", err)
			os.Exit(1)
		}
		out, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(out))
		return
	}

	if *launchTarget != "" {
		runQuickLaunch(*launchTarget)
		return
	}

	if *server {
		if *webMode {
			fmt.Fprintln(os.Stderr, "--web and --server cannot be combined")
			os.Exit(2)
		}
		if err := runServer(options, version); err != nil {
			fmt.Fprintln(os.Stderr, brand.Current().AppName+":", err)
			os.Exit(1)
		}
		return
	}
	runDesktop(version, *webMode, *restarted)
}

func takeEarlyCLI(w io.Writer, version string, showVersion, selfTest bool, cleanup func(), selfTestFn func()) bool {
	if showVersion {
		fmt.Fprintln(w, brand.Current().AppName+" "+version)
		return true
	}
	if cleanup != nil {
		cleanup()
	}
	if selfTest {
		if selfTestFn != nil {
			selfTestFn()
		}
		return true
	}
	return false
}

func runQuickLaunch(targetID string) {
	snap := detector.DetectAll()
	if !snap.ActiveClient.PortReachable {
		showMessageBox(
			"内置内核端口未就绪",
			fmt.Sprintf("未能连接到内置内核端口 (%s)，请先启动 %s 内核后重试。", snap.ActiveClient.ProxyURL, brand.Current().AppName),
			0x30,
		)
		return
	}
	if err := quickSyncAndLaunch(strings.ToLower(strings.TrimSpace(targetID)), false); err != nil {
		showMessageBox("启动失败", err.Error(), 0x10)
	}
}

func runSelfTest(allowNetwork bool) {
	snap := detector.DetectAll()
	result := map[string]any{"snapshot": snap}
	if allowNetwork {
		result["diagnostics"] = diagnostics.RunDiagnostics(snap.ActiveClient.Name, snap.ActiveClient.ProxyHost, snap.ActiveClient.MixedPort)
	} else {
		result["diagnostics"] = nil
		result["networkDiagnostics"] = "disabled; use --self-test --self-test-network to authorize"
	}
	out, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(out))
}

func runTunCommand(resident, install, uninstall bool, coreDir string) int {
	if resident {
		if err := tunservice.RunResident(coreDir); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			return 1
		}
		return 0
	}
	var err error
	if uninstall {
		err = tunservice.Uninstall(coreDir)
	} else if install {
		err = installTunWithOfflineCore(coreDir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		if strings.TrimSpace(coreDir) != "" {
			_ = tunservice.WriteTokenFile(filepath.Join(coreDir, tunservice.ServiceErrFile), []byte(err.Error()))
		}
		return 1
	}
	if strings.TrimSpace(coreDir) != "" {
		_ = os.Remove(filepath.Join(coreDir, tunservice.ServiceErrFile))
	}
	return 0
}
