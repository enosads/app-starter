package com.example.starter

import java.io.File

/** Um arquivo do monorepo, achado subindo a partir da pasta em que o teste roda. */
internal fun repoFile(path: String): String {
    val start = File(System.getProperty("user.dir") ?: ".").absoluteFile
    return generateSequence(start) { it.parentFile }
        .map { File(it, path) }
        .firstOrNull { it.isFile }
        ?.readText()
        ?: error("could not find $path going up from $start: this test only runs inside the monorepo")
}
