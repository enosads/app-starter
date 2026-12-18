package com.example.starter

import androidx.compose.material3.ColorScheme
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.luminance
import com.example.starter.ui.darkColors
import com.example.starter.ui.lightColors
import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/** O piso da WCAG para texto, 4,5:1, em cada par de cores que o app usa (ADR 08). */
class ContrastTest {
    private val pairs: Map<String, (ColorScheme) -> Pair<Color, Color>> = mapOf(
        "text" to { it.onSurface to it.surface },
        "text on card" to { it.onSurface to it.surfaceContainerHighest },
        "supporting text on card" to { it.onSurfaceVariant to it.surfaceContainerHighest },
        "button" to { it.onPrimary to it.primary },
        "text button" to { it.primary to it.surface },
        "text button on sheet" to { it.primary to it.surfaceContainerLow },
        "error" to { it.error to it.surface },
        "error on sheet" to { it.error to it.surfaceContainerLow },
    )

    @Test
    fun everyTextColorIsReadable() {
        val problems = listOf("light" to lightColors, "dark" to darkColors).flatMap { (theme, colors) ->
            pairs.mapNotNull { (name, pair) ->
                val (text, background) = pair(colors)
                val ratio = contrast(text, background)
                if (ratio < 4.5f) "$theme, $name: $ratio" else null
            }
        }
        assertEquals(emptyList<String>(), problems)
    }

    /** Cor cravada numa tela escapa da medição de cima: cor nova entra no `Theme.kt`. */
    @Test
    fun screensOnlyUseThemeColors() {
        val literal = Regex("""Color\(0x|Color\.(Red|Gray|DarkGray|LightGray|Blue|Green|Yellow|White|Black)\b""")
        assertTrue("the pattern broke", literal.containsMatchIn("Text(color = Color.Gray)"))
        val screens = repoDirectory("android/app/src/main/java/com/example/starter/ui")
            .walk().filter { it.extension == "kt" && it.name != "Theme.kt" }
        assertEquals(emptyList<String>(), screens.filter { literal.containsMatchIn(it.readText()) }.map(File::getName).toList())
    }

    private fun contrast(text: Color, background: Color): Float {
        val levels = listOf(text.compositeOver(background).luminance(), background.luminance()).sortedDescending()
        return (levels[0] + 0.05f) / (levels[1] + 0.05f)
    }
}
