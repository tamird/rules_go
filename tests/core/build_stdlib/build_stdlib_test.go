// Copyright 2022 The Bazel Authors. All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//    http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package build_stdlib_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/bazelbuild/rules_go/go/tools/bazel_testing"
)

func TestMain(m *testing.M) {
	bazel_testing.TestMain(m, bazel_testing.Args{
		Main: `
-- BUILD.bazel --
load("@io_bazel_rules_go//go:def.bzl", "go_binary", "go_library")
load("@analyzer//:disassemble.bzl", "disassemble")

disassemble(
    name = "disassemble",
    library = ":library",
)

go_binary(
    name = "program",
    srcs = ["main.go"],
	deps = [":library"],
	visibility = ["//visibility:public"],
)

go_library(
	name = "library",
	srcs = ["library.go"],
	importpath = "example.com/library"
)
-- analyzer/MODULE.bazel --
module(name = "analyzer")
bazel_dep(name = "rules_go")
go_sdk = use_extension("@rules_go//go:extensions.bzl", "go_sdk")
go_sdk.tools(names = ["objdump", "covdata"])
use_repo(go_sdk, "go_sdk_tools")
-- analyzer/BUILD.bazel --
-- analyzer/disassemble.bzl --
def _disassemble_impl(ctx):
    [archive] = ctx.attr.library[OutputGroupInfo].compilation_outputs.to_list()
    out = ctx.actions.declare_file("library.asm")
    ctx.actions.run_shell(
        inputs = [archive],
        tools = [ctx.executable._objdump],
        outputs = [out],
        arguments = [ctx.executable._objdump.path, archive.path, out.path],
        command = '"$1" "$2" > "$3"',
    )
    return [DefaultInfo(files = depset([out]))]

disassemble = rule(
    implementation = _disassemble_impl,
    attrs = {
        "library": attr.label(),
        "_objdump": attr.label(
            default = "@go_sdk_tools//:objdump",
            executable = True,
            cfg = "exec",
        ),
    },
)
-- main.go --
package main

import "example.com/library"

func main() {
	library.F()
}
-- library.go --
package library

func F() {}
`,
		ModuleFileSuffix: `
bazel_dep(name = "analyzer")
local_path_override(module_name = "analyzer", path = "analyzer")
`,
	})
}

const origWrapSDK = `_host_go_sdk.wrap(
    root_file = "@local_go_sdk//:ROOT",
)`

const toolchain120 = `_host_go_sdk.download(
    name = "go_sdk",
    version = "1.20rc1",
)`

// The wrapped SDK's repository name is derived by the extension, the downloaded
// one is named explicitly.
const origUseRepo = `use_repo(_host_go_sdk, go_sdk = "main___wrap_0")`

const downloadUseRepo = `use_repo(_host_go_sdk, "go_sdk")`

func TestSDKTool(t *testing.T) {
	// The disassembler must run on the execution platform even when the
	// archive it reads targets another platform.
	const platform = "--platforms=@io_bazel_rules_go//go/toolchain:linux_arm64"
	if err := bazel_testing.RunBazel("build", platform, "//:disassemble"); err != nil {
		t.Fatal(err)
	}
	path, err := bazel_testing.BazelOutput("cquery", platform, "--output=files", "//:disassemble")
	if err != nil {
		t.Fatal(err)
	}
	asm, err := os.ReadFile(string(bytes.TrimSpace(path)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(asm, []byte("TEXT example.com/library.F")) {
		t.Errorf("missing library.F disassembly in %q", asm)
	}
}

func TestBoringcryptoExperimentPresent(t *testing.T) {
	mustReplaceInFile(t, "MODULE.bazel", origWrapSDK, toolchain120)
	defer mustReplaceInFile(t, "MODULE.bazel", toolchain120, origWrapSDK)
	mustReplaceInFile(t, "MODULE.bazel", origUseRepo, downloadUseRepo)
	defer mustReplaceInFile(t, "MODULE.bazel", downloadUseRepo, origUseRepo)

	cmd := bazel_testing.BazelCmd("build", "//:program")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stdout
	if err := cmd.Run(); err != nil {
		t.Fatal("failed to run bazel build: ", err)
	}

}

func mustReplaceInFile(t *testing.T, path, old, new string) {
	t.Helper()
	if old == new {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(old)) {
		t.Fatalf("bytes to replace %q not found in file %q with contents, %q", old, path, data)
	}
	data = bytes.ReplaceAll(data, []byte(old), []byte(new))
	if err := os.WriteFile(path, data, 0666); err != nil {
		t.Fatal(err)
	}
}
