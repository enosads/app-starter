package com.example.starter.ui

import android.content.Context
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.example.starter.BuildConfig
import com.example.starter.data.ApiException
import com.example.starter.data.AppRelease
import com.example.starter.data.AuthRepository
import com.example.starter.data.ChangePasswordRequest
import com.example.starter.data.EmailCodeRequest
import com.example.starter.data.EmailRequest
import com.example.starter.data.FeatureFlags
import com.example.starter.data.Notifications
import com.example.starter.data.PasswordRequest
import com.example.starter.data.PhotoChange
import com.example.starter.data.ReadCache
import com.example.starter.data.ResetPasswordRequest
import com.example.starter.data.SocialAuth
import com.example.starter.data.UiText
import com.example.starter.data.User
import com.example.starter.data.isBelow
import kotlinx.coroutines.launch

/** Quem está usando o app. */
class AccountViewModel(private val repository: AuthRepository, private val cache: ReadCache) : ViewModel() {
    var user by mutableStateOf<User?>(null)
        private set

    /** A sessão morreu sozinha: a folha de login sobe por cima da tela (ADR 05). */
    var expired by mutableStateOf(false)
        private set

    /** Preenchido quando o servidor recusa esta versão do app (ADR 10). */
    var requiredUpdate by mutableStateOf<AppRelease?>(null)
        private set

    /** O servidor tem como enviar para Android (ADR 14). */
    var pushOffered by mutableStateOf(false)
        private set

    /** O client ID do Google (ADR 15). Nulo, o botão não aparece. */
    var googleClientId by mutableStateOf<String?>(null)
        private set

    var busy by mutableStateOf(false)
        private set
    var error by mutableStateOf<UiText?>(null)

    init {
        viewModelScope.launch { repository.sessionDidExpire.collect { expired = true } }
    }

    /**
     * Ao abrir e ao voltar do segundo plano. Falha aqui não é erro de tela: as bandeiras ficam
     * no último valor conhecido.
     */
    fun refresh() {
        viewModelScope.launch {
            runCatching { repository.call { app() } }.onSuccess { info ->
                FeatureFlags.apply(info.features)
                googleClientId = info.signIn.googleWebClientId
                pushOffered = "android" in info.pushPlatforms
                requiredUpdate = info.android?.takeIf { isBelow(BuildConfig.VERSION_NAME, it.minVersion) }
            }
            if (repository.hasSession) {
                runCatching { repository.call { me() } }.onSuccess {
                    user = it
                    registerDevice()
                }
            }
        }
    }

    /** Uma ação de formulário: trava o botão, e a falha vira a frase na tela. */
    private fun submit(onDone: () -> Unit = {}, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = null
        viewModelScope.launch {
            try {
                block()
                onDone()
            } catch (e: ApiException) {
                error = e.text
            } finally {
                busy = false
            }
        }
    }

    private fun enter(entered: User) {
        cache.clear()
        user = entered
        expired = false
        registerDevice()
    }

    private fun registerDevice() {
        Notifications.deviceToken?.let { viewModelScope.launch { repository.registerDevice(it) } }
    }

    /** O token chegou. Com conta, liga o aparelho a ela; sem conta, espera alguém entrar. */
    fun deviceTokenArrived() {
        if (user != null) registerDevice()
    }

    private fun leave() {
        repository.clearSession()
        cache.clear()
        user = null
        expired = false
    }

    fun signIn(email: String, password: String, onDone: () -> Unit) =
        submit(onDone) { enter(repository.signIn(email.trim(), password)) }

    fun signInWithGoogle(context: Context, onDone: () -> Unit) {
        val clientId = googleClientId ?: return
        submit {
            val token = SocialAuth.googleIdToken(context, clientId) ?: return@submit
            enter(repository.signInWithGoogle(token))
            onDone()
        }
    }

    fun signUp(name: String, email: String, password: String, onDone: () -> Unit) =
        submit(onDone) { enter(repository.signUp(name.trim(), email.trim(), password)) }

    fun requestPasswordCode(email: String, onDone: () -> Unit) =
        submit(onDone) { repository.call { forgotPassword(EmailRequest(email.trim())) } }

    fun resetPassword(email: String, code: String, password: String, onDone: () -> Unit) = submit(onDone) {
        repository.call { resetPassword(ResetPasswordRequest(email = email.trim(), code = code.trim(), newPassword = password)) }
        enter(repository.signIn(email.trim(), password))
    }

    fun updateProfile(name: String, photo: PhotoChange, onDone: () -> Unit) =
        submit(onDone) { user = repository.updateProfile(name.trim(), photo) }

    /** Confirmar o e-mail (ADR 12). */
    fun sendEmailCode(onDone: () -> Unit) = submit(onDone) { repository.call { sendEmailCode() } }

    fun confirmEmail(code: String, onDone: () -> Unit) =
        submit(onDone) { user = repository.call { confirmEmail(EmailCodeRequest(code.trim())) } }

    /**
     * O servidor derruba todas as sessões, inclusive esta: entra de novo com a senha nova. Sem
     * [current], a conta só entrava com Google ou Apple, e está criando a primeira.
     */
    fun changePassword(current: String?, new: String, onDone: () -> Unit) = submit(onDone) {
        repository.call { changePassword(ChangePasswordRequest(currentPassword = current, newPassword = new)) }
        user?.let { enter(repository.signIn(it.email, new)) }
    }

    fun deleteAccount(password: String?, onDone: () -> Unit) = submit(onDone) {
        repository.call { deleteAccount(PasswordRequest(password)) }
        leave()
    }

    fun signOut() {
        viewModelScope.launch {
            repository.signOut()
            leave()
        }
    }

    /** Fechou a folha de sessão expirada sem entrar. */
    fun giveUp() = leave()

    fun openTestNotebook(open: (String) -> Unit) = submit { open(repository.testNotebookUrl()) }
}
