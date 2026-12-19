package com.example.starter.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.example.starter.data.Account
import com.example.starter.data.ApiException
import com.example.starter.data.AuthRepository
import com.example.starter.data.Crash
import com.example.starter.data.Feature
import com.example.starter.data.FeatureRequest
import com.example.starter.data.Flags
import com.example.starter.data.Role
import com.example.starter.data.UiText
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** A administração. Só o servidor decide quem pode: esconder a tela é conforto. */
class AdminViewModel(private val repository: AuthRepository) : ViewModel() {
    var query by mutableStateOf("")
        private set
    var accounts by mutableStateOf<List<Account>>(emptyList())
        private set
    var nextCursor by mutableStateOf<String?>(null)
        private set
    var loaded by mutableStateOf(false)
        private set

    /** A pessoa aberta. É o `id`, e não a conta: a conta muda a cada permissão. */
    var selected by mutableStateOf<String?>(null)
    var features by mutableStateOf<List<Feature>>(emptyList())
        private set
    var crashes by mutableStateOf<List<Crash>?>(null)
        private set
    var openCrash by mutableStateOf<Crash?>(null)
    var error by mutableStateOf<UiText?>(null)

    private var searching: Job? = null

    private fun act(block: suspend () -> Unit): Job = viewModelScope.launch {
        try {
            block()
            error = null
        } catch (e: ApiException) {
            error = e.text
        }
    }

    /** Uma busca por palavra, e não por letra. A anterior é cancelada: a resposta dela já não serve. */
    fun search(text: String) {
        val typing = text != query
        query = text
        searching?.cancel()
        searching = act {
            if (typing) delay(300)
            val page = repository.call { accounts(text.trim()) }
            accounts = page.accounts
            nextCursor = page.nextCursor
            loaded = true
        }
    }

    fun loadMore() {
        val cursor = nextCursor ?: return
        searching = act {
            val page = repository.call { accounts(query.trim(), cursor) }
            accounts = accounts + page.accounts
            nextCursor = page.nextCursor
        }
    }

    /** A chave da tela lê o que o servidor respondeu: recusado, ela volta sozinha. */
    fun change(role: Role, account: Account, granted: Boolean) {
        act {
            val updated = repository.call { if (granted) grantRole(account.id, role.wire) else revokeRole(account.id, role.wire) }
            accounts = accounts.map { if (it.id == updated.id) updated else it }
        }
    }

    fun loadCrashes() {
        act { crashes = repository.call { crashes() }.crashes }
    }

    fun loadFeatures() {
        act { features = repository.call { features() }.features }
    }

    fun turn(feature: Feature, on: Boolean, onDone: () -> Unit) {
        act {
            repository.call { setFeature(feature.key, FeatureRequest(on)) }
            features = features.map { if (it.key == feature.key) it.copy(enabled = on) else it }
            onDone()
        }
    }
}

/** O que vale para quem usa o app: sem nada gravado, o valor de fábrica. */
val Feature.isOn: Boolean get() = enabled ?: Flags.factoryDefaults[key] ?: false
