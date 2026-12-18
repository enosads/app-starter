package com.example.starter

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** Texto de tela mora no `strings.xml` (ADR 11), e todo idioma tem todos eles. */
class TranslationsTest {
    private val main = repoDirectory("android/app/src/main")

    @Test
    fun everyLanguageHasEveryText() {
        val source = strings(File(main, "res/values/strings.xml"))
        assertTrue("no text was read", source.isNotEmpty())
        for (folder in File(main, "res").listFiles().orEmpty().filter { it.name.startsWith("values-") }) {
            val file = File(folder, "strings.xml").takeIf(File::exists) ?: continue
            val translated = strings(file)
            assertEquals("${folder.name}: missing or left over", source.keys, translated.keys)
            for ((name, text) in source) {
                assertEquals("${folder.name}/$name: values", values(text), values(translated.getValue(name)))
            }
        }
    }

    /** O texto escrito à mão numa tela não se traduz. */
    @Test
    fun screensHaveNoLiteralText() {
        val literal = Regex("""(\bText\(|contentDescription = |[lL]abel = |title = )"[^"]*[A-Za-z]{2}""")
        assertTrue("the pattern broke", literal.containsMatchIn("Text(\"Sign in\")"))
        val found = File(main, "java").walk().filter { it.extension == "kt" }.flatMap { file ->
            literal.findAll(file.readText()).map { "${file.name}: ${it.value}" }
        }
        assertEquals(emptyList<String>(), found.toList())
    }

    private fun values(text: String) = Regex("""%(\d+\$)?[sd]""").findAll(text).map { it.value }.sorted().toList()

    private fun strings(file: File): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
        return (0 until nodes.length).associate {
            nodes.item(it).attributes.getNamedItem("name").nodeValue to nodes.item(it).textContent
        }
    }
}
