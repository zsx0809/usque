package cmd

import (
	"log"

	"github.com/Diniboy1123/usque/api"
	"github.com/Diniboy1123/usque/config"
	"github.com/Diniboy1123/usque/internal"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "usque",
	Short: "Usque Warp CLI",
	Long:  "An unofficial Cloudflare Warp CLI that uses the MASQUE protocol and exposes the tunnel as various different services.",
	PersistentPreRun: func(cmd *cobra.Command, args []string) {
		configPath, err := cmd.Flags().GetString("config")
		if err != nil {
			log.Fatalf("Failed to get config path: %v", err)
		}

		requirePQ, err := cmd.Flags().GetBool("require-pq")
		if err != nil {
			log.Fatalf("Failed to get require-pq flag: %v", err)
		}
		api.RequirePQ = requirePQ

		noPQ, err := cmd.Flags().GetBool("no-pq")
		if err != nil {
			log.Fatalf("Failed to get no-pq flag: %v", err)
		}
		api.NoPQ = noPQ

		if configPath != "" {
			if err := config.LoadConfig(configPath); err != nil {
				log.Printf("Config file not found: %v", err)
				log.Printf("You may only use the register command to generate one.")
			}
		}
	},
}

func Execute() error {
	return rootCmd.Execute()
}

func init() {
	internal.InstallDefaultLogTZStamp()
	rootCmd.PersistentFlags().Bool("require-pq", false, "Only offer post-quantum hybrid (ML-KEM) key exchanges and abort if the endpoint negotiates anything else")
	rootCmd.PersistentFlags().Bool("no-pq", false, "Offer only classical P-256 (keeps the ClientHello under 1400-byte MTU links)")
	rootCmd.PersistentFlags().StringP("config", "c", "config.json", "config file (default is config.json)")
}
