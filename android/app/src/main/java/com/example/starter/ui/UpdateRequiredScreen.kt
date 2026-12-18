package com.example.starter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.example.starter.R

/** O servidor não atende mais esta versão (ADR 10). Toma o lugar do app inteiro. */
@Composable
fun UpdateRequiredScreen(storeUrl: String?) {
    val browser = LocalUriHandler.current
    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().padding(32.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(stringResource(R.string.update_the_app), style = MaterialTheme.typography.headlineSmall)
            Text(stringResource(R.string.this_version_no_longer_works_install_the), textAlign = TextAlign.Center)
            if (storeUrl != null) Button(onClick = { browser.openUri(storeUrl) }) { Text(stringResource(R.string.update)) }
        }
    }
}
