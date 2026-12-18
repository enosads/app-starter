package com.example.starter.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// O mesmo destaque do `AccentColor` do iOS.
private val lightColors = lightColorScheme(primary = Color(0xFF1F5FBF))
private val darkColors = darkColorScheme(primary = Color(0xFF8AB8FF))

@Composable
fun StarterTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = if (isSystemInDarkTheme()) darkColors else lightColors,
        content = content,
    )
}
