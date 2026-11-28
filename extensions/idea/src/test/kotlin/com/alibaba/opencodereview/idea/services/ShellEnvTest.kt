// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

package com.alibaba.opencodereview.idea.services

import java.nio.file.NoSuchFileException
import org.junit.Rule
import org.junit.rules.TemporaryFolder
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertTrue

class ShellEnvTest {
    @get:Rule val temp = TemporaryFolder()

    private val delim = "_OCR_ENV_DELIM_"

    @Test
    fun `parses env output between delimiter markers`() {
        val stdout = """
            some rc file noise
            $delim
            PATH=/usr/local/bin:/usr/bin
            SHELL=/bin/zsh
            $delim
            trailing noise
        """.trimIndent()
        val env = ShellEnv.parseEnvBlock(stdout)
        assertEquals("/usr/local/bin:/usr/bin", env["PATH"])
        assertEquals("/bin/zsh", env["SHELL"])
        assertEquals(2, env.size)
    }

    @Test
    fun `splits at the first equals sign when values contain equals signs`() {
        val env = ShellEnv.parseEnvBlock("$delim\nFOO=a=b=c\n$delim")
        assertEquals("a=b=c", env["FOO"])
    }

    @Test
    fun `empty string values preserve their keys`() {
        val env = ShellEnv.parseEnvBlock("$delim\nEMPTY=\n$delim")
        assertEquals("", env["EMPTY"])
    }

    @Test
    fun `lines without equals signs or starting with equals are ignored`() {
        val env = ShellEnv.parseEnvBlock("$delim\nnot an assignment\n=novalue\nOK=1\n$delim")
        assertEquals(mapOf("OK" to "1"), env)
    }

    @Test
    fun `missing delimiter markers return an empty map`() {
        assertTrue(ShellEnv.parseEnvBlock("PATH=/usr/bin").isEmpty())
        assertTrue(ShellEnv.parseEnvBlock("$delim\nPATH=/usr/bin").isEmpty())
        assertTrue(ShellEnv.parseEnvBlock("").isEmpty())
    }

    @Test
    fun `command names with invalid characters skip shell resolution`() {
        // Never interpolate invalid command names into a shell command, which would allow command injection.
        assertEquals("ocr; rm -rf /", ShellEnv.resolveBin("ocr; rm -rf /"))
        assertEquals("ocr\$(whoami)", ShellEnv.resolveBin("ocr\$(whoami)"))
    }

    @Test
    fun `Windows resolves the CLI and Node outside the workspace`() {
        val project = temp.newFolder("project")
        val prefix = temp.newFolder("npm prefix")
        val runtime = temp.newFolder("runtime")
        project.resolve("ocr.exe").createNewFile()
        project.resolve("node.exe").createNewFile()
        prefix.resolve("ocr.cmd").createNewFile()
        val launcher = prefix.resolve("node_modules/@alibaba-group/open-code-review/bin/ocr.js")
        launcher.parentFile.mkdirs()
        launcher.createNewFile()
        val node = runtime.resolve("node.exe").apply { createNewFile() }
        val path = ".;;$project;$prefix;$runtime"
        assertEquals(listOf(node.canonicalPath, launcher.canonicalPath), ShellEnv.windowsCommand("ocr", project, path))
        assertFailsWith<NoSuchFileException> { ShellEnv.windowsCommand("ocr", project, ".;$project") }
        assertFailsWith<NoSuchFileException> { ShellEnv.windowsCommand("node", project, ".;$project") }
    }
}
