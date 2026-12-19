package com.example.starter.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role.Companion.Switch as SwitchRole
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.example.starter.R
import com.example.starter.data.Account
import com.example.starter.data.Crash
import com.example.starter.data.Role

/** Gestão é destino, e não tarefa: tudo aqui é tela empilhada (ADR 08). */
@Composable
fun AdminScreen(onPeople: () -> Unit, onFeatures: () -> Unit, onCrashes: () -> Unit) {
    FormColumn {
        OutlinedButton(onClick = onPeople, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.people)) }
        OutlinedButton(onClick = onFeatures, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.features)) }
        OutlinedButton(onClick = onCrashes, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.crashes)) }
    }
}

@Composable
fun PeopleScreen(model: AdminViewModel, onPerson: (Account) -> Unit) {
    LaunchedEffect(Unit) { model.search(model.query) }
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            OutlinedTextField(
                model.query, model::search,
                label = { Text(stringResource(R.string.name_or_email)) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth().padding(16.dp),
            )
        }
        errorItem(model)
        if (model.loaded && model.accounts.isEmpty()) {
            item { Text(stringResource(R.string.nobody_found), Modifier.padding(16.dp)) }
        }
        items(model.accounts, key = { it.id }) { account ->
            val roles = Role.entries.filter { it.wire in account.roles }.map { stringResource(it.title) }
            ListItem(
                headlineContent = { Text(account.name) },
                supportingContent = { Text((listOf(account.email) + roles).joinToString(" · ")) },
                leadingContent = { Avatar(account.photoUrl, account.name, 40.dp) },
                modifier = Modifier.clickable { onPerson(account) },
            )
        }
        if (model.nextCursor != null) {
            item { TextButton(onClick = model::loadMore) { Text(stringResource(R.string.load_more)) } }
        }
    }
}

/** [myId] é quem está usando o app: ninguém tira o próprio `admin`, e o servidor também recusa. */
@Composable
fun PersonScreen(model: AdminViewModel, myId: String?) {
    DisposableEffect(Unit) { onDispose { model.error = null } }
    val account = model.accounts.find { it.id == model.selected } ?: return
    LazyColumn(Modifier.fillMaxSize()) {
        item {
            ListItem(
                headlineContent = { Text(account.name, style = MaterialTheme.typography.titleLarge) },
                supportingContent = { Text(account.email) },
                leadingContent = { Avatar(account.photoUrl, account.name, 56.dp) },
            )
            HorizontalDivider()
        }
        errorItem(model)
        items(Role.entries, key = { it.wire }) { role ->
            SwitchRow(
                stringResource(role.title), stringResource(role.explanation),
                checked = role.wire in account.roles,
                enabled = role != Role.ADMIN || account.id != myId,
            ) { model.change(role, account, it) }
        }
        item { Text(stringResource(R.string.changes_take_effect_right_away), Modifier.padding(16.dp)) }
    }
}

@Composable
fun FeaturesScreen(model: AdminViewModel, onChanged: () -> Unit) {
    LaunchedEffect(Unit) { model.loadFeatures() }
    LazyColumn(Modifier.fillMaxSize()) {
        errorItem(model)
        items(model.features, key = { it.key }) { feature ->
            SwitchRow(feature.key, null, checked = feature.isOn) { model.turn(feature, it, onChanged) }
        }
        item { Text(stringResource(R.string.shows_or_hides_the_feature_for_everyone), Modifier.padding(16.dp)) }
    }
}

/** As falhas dos apps, somadas pelo servidor (ADR 16). */
@Composable
fun CrashesScreen(model: AdminViewModel, onCrash: (Crash) -> Unit) {
    LaunchedEffect(Unit) { model.loadCrashes() }
    LazyColumn(Modifier.fillMaxSize()) {
        errorItem(model)
        if (model.crashes?.isEmpty() == true) {
            item { Text(stringResource(R.string.no_crashes), Modifier.padding(16.dp)) }
        }
        items(model.crashes.orEmpty(), key = { it.id }) { crash ->
            ListItem(
                headlineContent = { Text(crash.title.substringAfterLast('.')) },
                supportingContent = { Text(stringResource(R.string.system_version, crash.system, crash.appVersion)) },
                trailingContent = { Text(crash.times.toString()) },
                modifier = Modifier.clickable { onCrash(crash) },
            )
        }
    }
}

@Composable
fun CrashScreen(crash: Crash) {
    SelectionContainer {
        LazyColumn(Modifier.fillMaxSize().padding(horizontal = 16.dp)) {
            item {
                Text(crash.title, style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.system_version, crash.system, crash.appVersion))
            }
            items(crash.stack.lines()) {
                Text(it, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
            }
        }
    }
}

private fun LazyListScope.errorItem(model: AdminViewModel) {
    model.error?.let { item { Text(it.text(), Modifier.padding(16.dp), color = MaterialTheme.colorScheme.error) } }
}

/** A linha inteira é a chave: um alvo só, e o leitor de tela diz o nome junto do estado. */
@Composable
private fun SwitchRow(title: String, explanation: String?, checked: Boolean, enabled: Boolean = true, onChange: (Boolean) -> Unit) {
    ListItem(
        headlineContent = { Text(title) },
        supportingContent = explanation?.let { { Text(it) } },
        trailingContent = { Switch(checked, onCheckedChange = null, enabled = enabled) },
        modifier = Modifier.toggleable(checked, enabled = enabled, role = SwitchRole, onValueChange = onChange),
    )
}
