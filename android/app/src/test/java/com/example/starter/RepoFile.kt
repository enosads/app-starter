package com.example.starter

import java.io.File

/** Um arquivo do monorepo, achado subindo a partir da pasta em que o teste roda. */
internal fun repoFile(path: String): String = find(path) { it.isFile }.readText()

/** Os fontes Go de uma pasta do monorepo, juntos: as rotas moram no arquivo de cada domínio. */
internal fun goSources(path: String): String = repoDirectory(path)
    .listFiles { file -> file.name.endsWith(".go") && !file.name.endsWith("_test.go") }
    .orEmpty().sorted().joinToString("\n") { it.readText() }

internal fun repoDirectory(path: String): File = find(path) { it.isDirectory }

private fun find(path: String, accept: (File) -> Boolean): File {
    val start = File(System.getProperty("user.dir") ?: ".").absoluteFile
    return generateSequence(start) { it.parentFile }
        .map { File(it, path) }
        .firstOrNull(accept)
        ?: error("could not find $path going up from $start: this test only runs inside the monorepo")
}
