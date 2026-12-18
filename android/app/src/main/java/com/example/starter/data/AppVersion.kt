package com.example.starter.data

/**
 * Se [installed] está abaixo de [minimum] (ADR 10). Compara número a número: como texto, `1.10`
 * viria antes de `1.9`. Sufixo de build (`1.4.0-homolog`) não conta.
 */
fun isBelow(installed: String, minimum: String): Boolean {
    val (ours, theirs) = listOf(installed, minimum).map { version ->
        version.substringBefore('-').split('.').map { it.toIntOrNull() ?: 0 }
    }
    for (i in 0 until maxOf(ours.size, theirs.size)) {
        val difference = ours.getOrElse(i) { 0 } - theirs.getOrElse(i) { 0 }
        if (difference != 0) return difference < 0
    }
    return false
}
