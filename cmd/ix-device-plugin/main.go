/*
Copyright (c) 2024, Shanghai Iluvatar CoreX Semiconductor Co., Ltd.
All Rights Reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"flag"
	"fmt"
	"os"

	"gitee.com/deep-spark/ix-device-plugin/pkg/config"
	dpm "gitee.com/deep-spark/ix-device-plugin/pkg/dpm"
	"github.com/urfave/cli/v2"
	"k8s.io/klog/v2"
)

const LogDir = "/var/log/iluvatarcorex/ix-device-plugin"
const LogPath = "/var/log/iluvatarcorex/ix-device-plugin/ix-device-plugin.log"

func main() {
	klog.InitFlags(nil)

	manager := dpm.NewManager()
	c := cli.NewApp()
	c.Before = func(ctx *cli.Context) error {
		// Default behavior keeps logs on stderr only.
		flag.Set("logtostderr", "true")
		flag.Set("alsologtostderr", "true")
		flag.Set("stderrthreshold", "INFO")
		flag.Set("log_file", "")

		cfg, err := config.LoadConfig(ctx, c.Flags)
		if err != nil {
			return err
		}

		if !cfg.Flags.LogToFile {
			return nil
		}

		if err := os.MkdirAll(LogDir, 0755); err != nil {
			return fmt.Errorf("unable to create log directory %v: %v", LogDir, err)
		}

		flag.Set("logtostderr", "false")
		flag.Set("log_file", LogPath)
		return nil
	}
	c.Action = func(ctx *cli.Context) error {
		return manager.Run(ctx, c.Flags)
	}
	c.Name = "Iluvatar Device Plugin"
	c.Usage = "Iluvatar device plugin for Kubernetes"
	c.Flags = []cli.Flag{
		&cli.BoolFlag{
			Name:    "splitboard",
			Usage:   "chip is not exposed and managed by device plugin, versa board is managed by device plugin:\n\t\t[false, true]",
			EnvVars: []string{"SPLIT_BOARD"},
		},
		&cli.BoolFlag{
			Name:    "usevolcano",
			Usage:   "use volcano scheduler:\n\t\t[false, true]",
			EnvVars: []string{"USE_VOLCANO"},
		},
		&cli.BoolFlag{
			Name:    "reset_gpu",
			Usage:   "enable reset gpu mode:\n\t\t[false, true]",
			EnvVars: []string{"RESET_GPU"},
		},
		&cli.BoolFlag{
			Name:    "log_to_file",
			Usage:   "enable writing logs to log file:\n\t\t[false, true], default false",
			EnvVars: []string{"LOG_TO_FILE"},
		},
		&cli.BoolFlag{
			Name:    "pass-device-specs",
			Usage:   "pass DeviceSpecs to kubelet on Allocate so /dev/iluvatar* is in the devices cgroup (CPUManager / no-toolkit fallback). Default false",
			EnvVars: []string{"PASS_DEVICE_SPECS"},
		},
		&cli.StringSliceFlag{
			Name:    "device-list-strategy",
			Usage:   "how to pass allocated devices to the runtime:\n\t\t[envvar | volume-mounts | cdi-annotations | cdi-cri]",
			EnvVars: []string{"DEVICE_LIST_STRATEGY"},
		},
		&cli.StringFlag{
			Name:    "device-id-strategy",
			Usage:   "device identifier passed to the underlying runtime:\n\t\t[uuid | index]",
			EnvVars: []string{"DEVICE_ID_STRATEGY"},
		},
		&cli.StringFlag{
			Name:    "cdi-annotation-prefix",
			Usage:   "prefix for CDI annotations",
			EnvVars: []string{"CDI_ANNOTATION_PREFIX"},
		},
		&cli.StringFlag{
			Name:    "ix-cdi-hook-path",
			Usage:   "path to ix-cdi-hook on the host",
			EnvVars: []string{"IX_CDI_HOOK_PATH"},
		},
		&cli.StringFlag{
			Name:    "container-driver-root",
			Usage:   "driver root as seen inside the device-plugin container",
			EnvVars: []string{"CONTAINER_DRIVER_ROOT"},
		},
		&cli.StringFlag{
			Name:    "ix-driver-root",
			Usage:   "driver root on the host used when rewriting CDI hostPath",
			EnvVars: []string{"IX_DRIVER_ROOT"},
		},
		&cli.StringFlag{
			Name:    "ix-dev-root",
			Usage:   "dev root on the host used when rewriting CDI device nodes",
			EnvVars: []string{"IX_DEV_ROOT"},
		},
	}

	defer klog.Flush()

	err := c.Run(os.Args)
	if err != nil {
		klog.Error(err)
		klog.Flush()
		os.Exit(1)
	}
}
