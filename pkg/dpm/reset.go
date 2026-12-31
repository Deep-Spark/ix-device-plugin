package dpm

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"gitee.com/deep-spark/ix-device-plugin/pkg/gpuallocator"
	"gitee.com/deep-spark/ix-device-plugin/pkg/ixml"
	"k8s.io/klog/v2"
)

const (
	defaultResetGpuHealthGrace = 30 * time.Second
	resetProcessWaitTimeout    = 3 * time.Second
	resetProcessPollInterval   = 100 * time.Millisecond
	resetStatusIdle            = uint32(0)
	resetStatusInProgress      = uint32(1)
)

var ixsmiBinPaths = []string{
	"/driver-root/bin/ixsmi",
	"/driver-root/corex/bin/ixsmi",
}

func lookupIxsmi() (string, error) {
	for _, path := range ixsmiBinPaths {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path, nil
		}
	}
	return "", fmt.Errorf("ixsmi not found in %s", strings.Join(ixsmiBinPaths, ", "))
}

func (p *iluvatarDevicePlugin) resetAllocateDevicesByCommand(uuids []string) error {
	if p.devSet == nil || p.devSet.Cfg == nil || !p.devSet.Cfg.Flags.ResetGpu {
		return nil
	}

	p.resetAllocateMu.Lock()
	defer p.resetAllocateMu.Unlock()

	if len(uuids) == 0 {
		return nil
	}

	// ixmlDeviceGetGpuBusyStatus was removed from go-ixml.
	// TODO ixml api support dev.DeviceGetGpuBusyStatus()
	// check gpu not busy and skip to reset

	resetFn := func() error {
		klog.Info("all GPU reset participants are ready; starting command reset")
		defer func() {
			if err := ixml.Init(); err != nil {
				klog.Errorf("allocate re-init ixml after reset failed: %v", err)
			}
			if err := p.devSet.RebuildNow(); err != nil {
				klog.Errorf("allocate rebuild DeviceSet after reset failed: %v", err)
			}
		}()

		p.setResetHealthGraceForGpus(uuids, p.getResetGpuHealthGraceDuration())
		p.devSet.BeginResetUdevSuppressForGpus(uuids)
		defer p.devSet.EndResetUdevSuppressForGpus(uuids)

		if err := ixml.Shutdown(); err != nil {
			return fmt.Errorf("allocate shutdown ixml before reset failed: %v", err)
		}

		ixsmi, err := lookupIxsmi()
		if err != nil {
			return fmt.Errorf("allocate locate ixsmi failed: %v", err)
		}
		cmd := exec.Command(ixsmi, "-r", "-i", strings.Join(uuids, ","))
		klog.Infof("allocate reset devices command: %s start...", cmd.String())
		output, err := cmd.CombinedOutput()
		if err != nil {
			klog.Errorf("failed to reset devices: %v, output: %s", err, strings.TrimSpace(string(output)))
			return fmt.Errorf("failed to reset devices: %v, output: %s", err, strings.TrimSpace(string(output)))
		}
		klog.Infof("allocate reset devices command: %s end, output: %s", cmd.String(), strings.TrimSpace(string(output)))
		return nil
	}

	return p.resetClient.Coordinate(context.Background(), resetFn)
}

func (p *iluvatarDevicePlugin) resetAllocateDevices(resetUUIDList []string) error {
	if p.devSet == nil || p.devSet.Cfg == nil || !p.devSet.Cfg.Flags.ResetGpu {
		return nil
	}

	klog.Info("Allocate reset lock waiting")
	p.resetAllocateMu.Lock()
	defer p.resetAllocateMu.Unlock()
	klog.Info("Allocate reset lock acquired")

	checkedUUID := map[string]struct{}{}
	for _, id := range resetUUIDList {
		uuid := gpuallocator.Alias(id).Prefix()
		if uuid == "" {
			continue
		}
		if _, seen := checkedUUID[uuid]; seen {
			continue
		}
		checkedUUID[uuid] = struct{}{}
		if err := p.resetAllocateSingleDevice(uuid); err != nil {
			klog.Errorf("Allocate reset gpu %s failed: %v", uuid, err)
			return err
		}
	}
	return nil
}

func (p *iluvatarDevicePlugin) resetAllocateSingleDevice(uuid string) error {
	start := time.Now()

	dev, err := ixml.NewDeviceByUUID(uuid)
	if err != nil {
		return fmt.Errorf("allocate get device by uuid '%s' failed: %v", uuid, err)
	}

	// ixmlDeviceGetGpuBusyStatus was removed from go-ixml.
	// busy, err := dev.DeviceGetGpuBusyStatus()
	// if err != nil {
	// 	return fmt.Errorf("allocate query gpu busy status for '%s' failed: %v", uuid, err)
	// }
	//
	// klog.Infof("Allocate reset gpu: %s, busy=%d", uuid, busy)
	// if busy == 0 {
	// 	return nil
	// }
	klog.Warningf("Allocate reset gpu %s reset start...", uuid)

	// ixmlDeviceFastClearDevice was removed from go-ixml.
	// if err := dev.DeviceFastClearDevice(uuid); err != nil {
	// 	return fmt.Errorf("allocate fast clear gpu '%s' failed: %v", uuid, err)
	// }

	if err := dev.DeviceSetResetStatus(resetStatusInProgress); err != nil {
		return fmt.Errorf("allocate set reset status=1 for gpu '%s' failed: %v", uuid, err)
	}

	time.Sleep(2 * time.Second)

	if err := waitComputeProcessesReadyForReset(dev, uuid); err != nil {
		return err
	}

	// Set reset health grace duration for the GPU.
	p.setResetHealthGrace(uuid, p.getResetGpuHealthGraceDuration())

	p.devSet.BeginResetUdevSuppress(uuid)
	defer p.devSet.EndResetUdevSuppress(uuid)

	if err := dev.DeviceReset(uuid); err != nil {
		return clearResetStatusOnFailure(dev, uuid, fmt.Errorf("allocate reset gpu '%s' failed: %v", uuid, err))
	}

	if err := dev.DeviceSetResetStatus(resetStatusIdle); err != nil {
		klog.Errorf("allocate set reset status=0 for gpu '%s' failed: %v and try to re-init ixml", uuid, err)
		if err := ixml.Shutdown(); err != nil {
			return fmt.Errorf("allocate shutdown ixml after gpu '%s' reset failed: %v", uuid, err)
		}
		if err := ixml.Init(); err != nil {
			return fmt.Errorf("allocate re-init ixml after gpu '%s' reset failed: %v", uuid, err)
		}
		if err := p.devSet.RebuildNow(); err != nil {
			return fmt.Errorf("allocate rebuild DeviceSet after gpu '%s' reset failed: %v", uuid, err)
		}
		dev, err = ixml.NewDeviceByUUID(uuid)
		if err != nil {
			return fmt.Errorf("allocate re-get device by uuid '%s' after re-init ixml failed: %v", uuid, err)
		}
		if err := dev.DeviceSetResetStatus(resetStatusIdle); err != nil {
			return fmt.Errorf("allocate set reset status=0 for gpu '%s' failed: %v", uuid, err)
		}
	}

	klog.Infof("Allocate reset gpu %s success cost %v", uuid, time.Since(start))
	return nil
}

func (p *iluvatarDevicePlugin) getResetGpuHealthGraceDuration() time.Duration {
	return defaultResetGpuHealthGrace
}

func waitComputeProcessesReadyForReset(dev ixml.Device, uuid string) error {
	// Safety check: repeatedly verify whether business/compute processes are still running.
	deadline := time.Now().Add(resetProcessWaitTimeout)
	for {
		processInfos, err := dev.DeviceGetComputeAllProcesses()
		if err != nil {
			return clearResetStatusOnFailure(dev, uuid, fmt.Errorf("allocate query compute processes for '%s' failed: %v", uuid, err))
		}
		// TODO fix get self ix-device-plugin pod and ixexporter pod pid and thread id
		if ixml.CanReset(processInfos) {
			klog.Infof("Allocate reset gpu %s compute processes exit: processInfos=%v", uuid, processInfos)
			return nil
		}
		if time.Now().After(deadline) {
			klog.Errorf("Allocate reset gpu %s compute processes still running after %s (procceInfos=%v)", uuid, resetProcessWaitTimeout, processInfos)
			return clearResetStatusOnFailure(
				dev,
				uuid,
				fmt.Errorf("allocate reset gpu '%s' aborted: compute processes still running after %s (processInfos=%v) need manual intervention",
					uuid, resetProcessWaitTimeout, processInfos),
			)
		}
		time.Sleep(resetProcessPollInterval)
	}
}

func clearResetStatusOnFailure(dev ixml.Device, uuid string, baseErr error) error {
	if clearErr := dev.DeviceSetResetStatus(resetStatusIdle); clearErr != nil {
		return fmt.Errorf("%v, and failed to set reset status=0 for gpu '%s': %v", baseErr, uuid, clearErr)
	}
	return baseErr
}
