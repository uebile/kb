# Optional offline syntax checks

Set KB_SYNTAX_HOME to a trusted, read-only absolute directory outside the source tree. Place typescript.cjs and the official TypeScript 5.9.3 lib/typescript.js there. Compile Syntax.java with javac -proc:none using Kotlin compiler embeddable, stdlib and script runtime 2.2.21, coroutines core JVM 1.8.0 and trove4j 1.0.20200330. Place the classes and jars in that same directory. Java 17 and Node 18 or newer must be on the operator's PATH.

Only a failed parse of a supported UTF-8 source up to 2 MiB invokes an additional parser. The helpers parse in memory without project settings or execution. They return byte offsets for a second structural pass. Signatures use original TS source, but import types inside the projection are not runtime imports. Kotlin joins clauses and separates compact declarations while retaining original line numbers. A successful second parse is syntactic evidence only. Unhandled errors remain visible. Run in a restricted environment with read-only tools, no network and a memory limit.

KB_FILE_COVERAGE=1 adds per-file status to the JSON summary. A template status identifies a diagnostic with an assignment-like placeholder. The separate indexed flag records whether any structural information survived. Use synthetic samples for tests.
