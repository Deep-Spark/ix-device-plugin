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

package ixml

import (
	"fmt"
	"sync"

	"gitee.com/deep-spark/go-ixml/pkg/dl"
)

import "C"

const (
	ixmlLibraryName      = "libixml.so"
	ixmlLibraryLoadFlags = dl.RTLD_LAZY | dl.RTLD_GLOBAL
)

type dynamicLibrary interface {
	Open() error
	Close() error
}

type library struct {
	sync.Mutex
	path     string
	refcount refcount
	dl       dynamicLibrary
}

var libixml = newLibrary()

func newLibrary() *library {
	return &library{path: ixmlLibraryName}
}

// Init loads libixml if needed and calls the C init.
// Nested Init/Shutdown pairs are reference-counted (same as go-nvml).
func Init() Return {
	return libixml.init("")
}

// AbsInit is Init with an explicit library path. The path is used only on the
// first successful load; later nested inits reuse the already-open library.
func AbsInit(path string) Return {
	return libixml.init(path)
}

// Shutdown decrements the C and Go library reference counts.
// The dynamic library is closed only when the last Init is matched.
func Shutdown() Return {
	return libixml.shutdown()
}

func (l *library) init(path string) Return {
	if err := l.load(path); err != nil {
		return ERROR_LIBRARY_NOT_FOUND
	}
	return nvmlInit()
}

func (l *library) shutdown() Return {
	ret := nvmlShutdown()
	if ret != SUCCESS {
		return ret
	}
	if err := l.close(); err != nil {
		return ERROR_UNKNOWN
	}
	return ret
}

// load opens the dynamic library. Nested calls increment refcount and skip Open.
func (l *library) load(path string) (rerr error) {
	l.Lock()
	defer l.Unlock()

	defer func() { l.refcount.IncOnNoError(rerr) }()
	if l.refcount > 0 {
		return nil
	}

	if path == "" {
		path = l.path
	}
	if path == "" {
		path = ixmlLibraryName
	}
	if l.dl == nil {
		l.dl = dl.New(path, ixmlLibraryLoadFlags)
		l.path = path
	}

	if err := l.dl.Open(); err != nil {
		return fmt.Errorf("error opening %s: %w", path, err)
	}
	return nil
}

// close closes the dynamic library only on the last matching Shutdown.
func (l *library) close() (rerr error) {
	l.Lock()
	defer l.Unlock()

	defer func() { l.refcount.DecOnNoError(rerr) }()
	if l.refcount != 1 {
		return nil
	}
	if l.dl == nil {
		return nil
	}
	if err := l.dl.Close(); err != nil {
		return fmt.Errorf("error closing %s: %w", l.path, err)
	}
	return nil
}
