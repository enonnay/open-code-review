// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 alibaba/open-code-review Contributors

import java.nio.file.Files;
import java.nio.file.Path;

class review {
    public static void main(String[] args) throws Exception {
        System.out.print(Files.readString(Path.of("result.json")));
        System.err.println("Error: provider timed out");
        System.exit(Integer.parseInt(Files.readString(Path.of("exit-code"))));
    }
}
