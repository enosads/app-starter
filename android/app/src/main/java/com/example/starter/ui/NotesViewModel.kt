package com.example.starter.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.example.starter.data.ApiException
import com.example.starter.data.AuthRepository
import com.example.starter.data.CacheNotice
import com.example.starter.data.Note
import com.example.starter.data.NoteRequest
import com.example.starter.data.ReadCache
import com.example.starter.data.UiText
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** A lista de avisos: disco primeiro, rede por cima (ADR 07). */
class NotesViewModel(private val repository: AuthRepository, private val cache: ReadCache) : ViewModel() {
    var notes by mutableStateOf<List<Note>>(emptyList())
        private set
    var nextCursor by mutableStateOf<String?>(null)
        private set
    var notice by mutableStateOf<CacheNotice?>(null)
        private set
    var loading by mutableStateOf(false)
        private set
    var loaded by mutableStateOf(false)
        private set
    var error by mutableStateOf<UiText?>(null)

    init {
        load()
    }

    fun load() {
        viewModelScope.launch {
            loading = true
            if (!loaded) withContext(Dispatchers.IO) { cache.notes() }?.let { notes = it.notes }
            try {
                val page = repository.call { notes() }
                notes = page.notes
                nextCursor = page.nextCursor
                notice = null
                error = null
                loaded = true
                withContext(Dispatchers.IO) { cache.store(page.notes) }
            } catch (e: ApiException) {
                val snapshot = withContext(Dispatchers.IO) { cache.notes() }
                // Com algo na tela, a faixa toma o lugar da linha de erro.
                if (snapshot != null && notes.isNotEmpty()) {
                    nextCursor = null
                    notice = CacheNotice(e.offline, snapshot.savedAt)
                } else {
                    error = e.text
                }
            } finally {
                loading = false
            }
        }
    }

    /** Uma ação sobre a lista: a falha vira a frase na tela. */
    private fun act(block: suspend () -> Unit) {
        viewModelScope.launch {
            try {
                error = null
                block()
            } catch (e: ApiException) {
                error = e.text
            }
        }
    }

    private suspend fun replace(updated: List<Note>) {
        notes = updated
        withContext(Dispatchers.IO) { cache.store(updated) }
    }

    fun loadMore() {
        val cursor = nextCursor ?: return
        act {
            val page = repository.call { notes(cursor) }
            notes = notes + page.notes
            nextCursor = page.nextCursor
        }
    }

    fun publish(title: String, body: String, onDone: () -> Unit) = act {
        val note = repository.call { createNote(NoteRequest(title = title.trim(), body = body)) }
        replace(listOf(note) + notes)
        onDone()
    }

    fun delete(note: Note) = act {
        repository.call { deleteNote(note.id) }
        replace(notes.filterNot { it.id == note.id })
    }
}
