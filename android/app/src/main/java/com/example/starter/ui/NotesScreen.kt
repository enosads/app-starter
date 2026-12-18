package com.example.starter.ui

import android.content.Intent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Delete
import androidx.compose.material.icons.filled.Share
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.example.starter.R
import com.example.starter.data.Flags
import com.example.starter.data.Note
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NotesScreen(model: NotesViewModel, canPublish: Boolean, modifier: Modifier = Modifier) {
    var deleting by remember { mutableStateOf<Note?>(null) }
    PullToRefreshBox(isRefreshing = model.loading, onRefresh = model::load, modifier = modifier.fillMaxSize()) {
        LazyColumn(
            modifier = Modifier.fillMaxSize(),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            model.notice?.let { notice ->
                item { Text(notice.text().text(), style = MaterialTheme.typography.bodySmall) }
            }
            if (model.error != null) item { ErrorLine(model.error) }
            if (model.loaded && model.notes.isEmpty()) item { Text(stringResource(R.string.no_notes_yet)) }
            items(model.notes, key = { it.id }) { note ->
                NoteCard(note, canPublish, onDelete = { deleting = note })
            }
            if (model.nextCursor != null) {
                item { TextButton(onClick = model::loadMore) { Text(stringResource(R.string.load_more)) } }
            }
        }
    }
    deleting?.let { note ->
        AlertDialog(
            onDismissRequest = { deleting = null },
            title = { Text(stringResource(R.string.delete_this_note)) },
            text = { Text(note.title) },
            confirmButton = {
                TextButton(onClick = { deleting = null; model.delete(note) }) { Text(stringResource(R.string.delete)) }
            },
            dismissButton = { TextButton(onClick = { deleting = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

private val noteDate = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.MEDIUM, FormatStyle.SHORT)

@Composable
private fun NoteCard(note: Note, canPublish: Boolean, onDelete: () -> Unit) {
    val context = LocalContext.current
    Card(Modifier.fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(note.title, style = MaterialTheme.typography.titleMedium, modifier = Modifier.weight(1f))
                if (Flags.noteShare) {
                    IconButton(onClick = {
                        val send = Intent(Intent.ACTION_SEND)
                            .setType("text/plain")
                            .putExtra(Intent.EXTRA_TEXT, note.title + "\n\n" + note.body)
                        context.startActivity(Intent.createChooser(send, null))
                    }) { Icon(Icons.Filled.Share, contentDescription = stringResource(R.string.share_note)) }
                }
                if (canPublish) {
                    IconButton(onClick = onDelete) { Icon(Icons.Filled.Delete, contentDescription = stringResource(R.string.delete_note)) }
                }
            }
            if (note.body.isNotEmpty()) Text(note.body)
            Text(
                note.createdAt.atZoneSameInstant(ZoneId.systemDefault()).format(noteDate),
                style = MaterialTheme.typography.bodySmall,
            )
        }
    }
}

/** Tarefa com começo e fim: é folha, e não tela (ADR 08). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NoteEditorSheet(model: NotesViewModel, onDismiss: () -> Unit) {
    var title by rememberSaveable { mutableStateOf("") }
    var body by rememberSaveable { mutableStateOf("") }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        Column(
            Modifier.padding(16.dp).imePadding(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(stringResource(R.string.new_note), style = MaterialTheme.typography.titleLarge)
            OutlinedTextField(title, { title = it }, label = { Text(stringResource(R.string.title)) }, singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(body, { body = it }, label = { Text(stringResource(R.string.text)) }, minLines = 5, modifier = Modifier.fillMaxWidth())
            ErrorLine(model.error)
            Button(
                onClick = { model.publish(title, body, onDismiss) },
                enabled = title.isNotBlank(),
                modifier = Modifier.fillMaxWidth(),
            ) { Text(stringResource(R.string.publish)) }
        }
    }
}
