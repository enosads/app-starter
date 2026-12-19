package com.example.starter.ui

import android.Manifest.permission.POST_NOTIFICATIONS
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.platform.LocalAutofillManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import com.example.starter.BuildConfig
import com.example.starter.R
import com.example.starter.data.Notifications
import com.example.starter.data.Role
import com.example.starter.data.UiText
import com.example.starter.data.can

@Composable
fun AccountScreen(
    model: AccountViewModel,
    onSignIn: () -> Unit,
    onConfirmEmail: () -> Unit,
    onChangePassword: () -> Unit,
    onDeleteAccount: () -> Unit,
    onAdmin: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val browser = LocalUriHandler.current
    var editing by rememberSaveable { mutableStateOf(false) }
    if (editing) EditProfileSheet(model) { editing = false }
    FormColumn(modifier) {
        val user = model.user
        if (user == null) {
            Text(stringResource(R.string.you_can_read_the_notes_without_an))
            Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.sign_in)) }
            LegalLinks()
            return@FormColumn
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Avatar(user.photoUrl, user.name, 56.dp)
            Column {
                Text(user.name, style = MaterialTheme.typography.titleLarge)
                Text(user.email)
            }
        }
        OutlinedButton(onClick = { editing = true }, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.edit_profile)) }
        if (!user.emailVerified) {
            OutlinedButton(onClick = onConfirmEmail, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.confirm_email)) }
        }
        NotificationsButton(model.pushOffered)
        if (user.can(Role.ADMIN)) {
            OutlinedButton(onClick = onAdmin, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.administration)) }
        }
        if (user.can(Role.TESTS)) {
            OutlinedButton(
                onClick = { model.openTestNotebook(browser::openUri) },
                enabled = !model.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text(stringResource(R.string.test_notebook)) }
        }
        ErrorLine(model.error)
        OutlinedButton(onClick = onChangePassword, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(if (user.hasPassword) R.string.change_password else R.string.create_password))
        }
        OutlinedButton(onClick = onDeleteAccount, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.delete_account)) }
        TextButton(onClick = model::signOut, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.sign_out)) }
        LegalLinks()
    }
}

/** A pessoa prova que o e-mail é dela com um código (ADR 12). O código só sai quando ela pede. */
@Composable
fun ConfirmEmailScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var sent by rememberSaveable { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    ClearErrorOnLeave(model)
    val send = { model.sendEmailCode { sent = true; code = "" } }
    FormColumn(modifier) {
        Text(stringResource(if (sent) R.string.we_sent_a_code_to else R.string.we_will_send_a_code_to, model.user?.email.orEmpty()))
        if (sent) CodeField(code) { code = it }
        ErrorLine(model.error)
        Button(
            onClick = { if (sent) model.confirmEmail(code, onDone) else send() },
            enabled = !model.busy && (!sent || code.isNotEmpty()),
            modifier = Modifier.fillMaxWidth(),
        ) { Text(stringResource(if (sent) R.string.confirm_email else R.string.send_code)) }
        if (sent) TextButton(onClick = send, enabled = !model.busy) { Text(stringResource(R.string.send_another_code)) }
    }
}

@Composable
fun ChangePasswordScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var current by remember { mutableStateOf("") }
    var new by remember { mutableStateOf("") }
    val hasPassword = model.user?.hasPassword != false
    ClearErrorOnLeave(model)
    val autofill = LocalAutofillManager.current
    val changed = {
        autofill?.commit()
        onDone()
    }
    FormColumn(modifier) {
        if (hasPassword) PasswordField(stringResource(R.string.current_password), current, ContentType.Password) { current = it }
        PasswordField(stringResource(R.string.new_password), new, ContentType.NewPassword) { new = it }
        Text(stringResource(R.string.the_other_devices_you_signed_in_on))
        ErrorLine(model.error)
        Button(
            onClick = { model.changePassword(current.takeIf { hasPassword }, new, changed) },
            enabled = (!hasPassword || current.isNotEmpty()) && new.isNotEmpty() && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text(stringResource(if (hasPassword) R.string.change_password else R.string.create_password)) }
    }
}

/** As lojas exigem que a exclusão exista **dentro** do app. */
@Composable
fun DeleteAccountScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var password by remember { mutableStateOf("") }
    var confirming by remember { mutableStateOf(false) }
    // Quem só entra com Google ou Apple não tem senha para digitar: a sessão basta.
    val hasPassword = model.user?.hasPassword != false
    ClearErrorOnLeave(model)
    FormColumn(modifier) {
        Text(stringResource(R.string.the_account_and_your_data_are_deleted))
        if (hasPassword) PasswordField(stringResource(R.string.password), password, ContentType.Password) { password = it }
        ErrorLine(model.error)
        Button(
            onClick = { confirming = true },
            enabled = (!hasPassword || password.isNotEmpty()) && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text(stringResource(R.string.delete_account)) }
    }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text(stringResource(R.string.delete_the_account_for_good)) },
            confirmButton = {
                TextButton(onClick = { confirming = false; model.deleteAccount(password.takeIf { hasPassword }, onDone) }) {
                    Text(stringResource(R.string.delete_account))
                }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

private enum class SignInMode(@StringRes val title: Int, @StringRes val action: Int) {
    SIGN_IN(R.string.sign_in, R.string.sign_in),
    SIGN_UP(R.string.create_account, R.string.create_account),
    ASK_CODE(R.string.recover_password, R.string.send_code),
    USE_CODE(R.string.recover_password, R.string.change_password_and_sign_in),
}

/** Entrar, criar conta e recuperar a senha, numa folha só. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SignInSheet(model: AccountViewModel, onDismiss: () -> Unit) {
    var mode by rememberSaveable { mutableStateOf(SignInMode.SIGN_IN) }
    var name by rememberSaveable { mutableStateOf("") }
    var email by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var code by remember { mutableStateOf("") }
    ClearErrorOnLeave(model)

    fun change(next: SignInMode) {
        mode = next
        model.error = null
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
    ) {
        // Só depois de o servidor aceitar: é quando o Android oferece guardar a senha.
        val autofill = LocalAutofillManager.current
        val entered = {
            autofill?.commit()
            onDismiss()
        }
        FormColumn(Modifier.imePadding()) {
            Text(stringResource(mode.title), style = MaterialTheme.typography.titleLarge)
            if (model.expired) Text(stringResource(R.string.your_session_expired_sign_in_again_to))
            if (mode == SignInMode.SIGN_UP) {
                OutlinedTextField(name, { name = it }, label = { Text(stringResource(R.string.name)) }, singleLine = true, modifier = Modifier.fillMaxWidth().semantics { contentType = ContentType.PersonFullName })
            }
            OutlinedTextField(
                email, { email = it },
                label = { Text(stringResource(R.string.email)) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                modifier = Modifier.fillMaxWidth().semantics { contentType = ContentType.Username + ContentType.EmailAddress },
            )
            if (mode == SignInMode.USE_CODE) CodeField(code) { code = it }
            if (mode != SignInMode.ASK_CODE) {
                PasswordField(
                    stringResource(if (mode == SignInMode.USE_CODE) R.string.new_password else R.string.password),
                    password,
                    if (mode == SignInMode.SIGN_IN) ContentType.Password else ContentType.NewPassword,
                ) { password = it }
            }
            if (mode == SignInMode.SIGN_UP) Consent()
            ErrorLine(model.error)
            Button(
                onClick = {
                    when (mode) {
                        SignInMode.SIGN_IN -> model.signIn(email, password, entered)
                        SignInMode.SIGN_UP -> model.signUp(name, email, password, entered)
                        SignInMode.ASK_CODE -> model.requestPasswordCode(email) { change(SignInMode.USE_CODE) }
                        SignInMode.USE_CODE -> model.resetPassword(email, code, password, entered)
                    }
                },
                enabled = !model.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text(stringResource(mode.action)) }
            if (mode == SignInMode.SIGN_IN) {
                TextButton(onClick = { change(SignInMode.SIGN_UP) }) { Text(stringResource(R.string.create_account)) }
                TextButton(onClick = { change(SignInMode.ASK_CODE) }) { Text(stringResource(R.string.i_forgot_my_password)) }
            } else {
                TextButton(onClick = { change(SignInMode.SIGN_IN) }) { Text(stringResource(R.string.i_already_have_an_account)) }
            }
            if (model.googleClientId != null && (mode == SignInMode.SIGN_IN || mode == SignInMode.SIGN_UP)) {
                val context = LocalContext.current
                OutlinedButton(
                    onClick = { model.signInWithGoogle(context, onDismiss) },
                    enabled = !model.busy,
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(stringResource(R.string.sign_in_with_google)) }
                if (mode == SignInMode.SIGN_IN) Consent()
            }
        }
    }
}

// --- as peças dos formulários ---

/**
 * Ligar as notificações (ADR 14). A permissão só se pede quando a pessoa toca: depois de duas
 * recusas o Android não pergunta mais, e aí o botão leva aos ajustes.
 */
@Composable
private fun NotificationsButton(offered: Boolean) {
    val context = LocalContext.current
    var allowed by remember { mutableStateOf(Notifications.allowed(context)) }
    // Ao voltar dos ajustes.
    LifecycleStartEffect(Unit) {
        allowed = Notifications.allowed(context)
        onStopOrDispose { }
    }
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        allowed = granted
        if (!granted) {
            context.startActivity(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName),
            )
        }
    }
    if (!offered || allowed || !Notifications.available(context) || Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU) return
    OutlinedButton(onClick = { ask.launch(POST_NOTIFICATIONS) }, modifier = Modifier.fillMaxWidth()) {
        Text(stringResource(R.string.turn_on_notifications))
    }
    Text(stringResource(R.string.you_are_told_when_there_is_a_new_note))
}

/** As lojas pedem o aceite antes de a conta existir, e entrar com o Google também a cria. */
@Composable
private fun Consent() {
    Text(stringResource(R.string.by_creating_an_account_you_agree))
    LegalLinks()
}

/** As páginas que as lojas pedem (ADR 13). */
@Composable
private fun LegalLinks() {
    val browser = LocalUriHandler.current
    val site = BuildConfig.API_BASE_URL.trimEnd('/')
    Column {
        TextButton(onClick = { browser.openUri("$site/privacy") }) { Text(stringResource(R.string.privacy_policy)) }
        TextButton(onClick = { browser.openUri("$site/terms") }) { Text(stringResource(R.string.terms_of_use)) }
    }
}

@Composable
internal fun FormColumn(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(
        modifier = modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        content = content,
    )
}

@Composable
private fun CodeField(value: String, onChange: (String) -> Unit) {
    OutlinedTextField(
        value, onChange,
        label = { Text(stringResource(R.string.digit_6_digit_code)) },
        singleLine = true,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
        modifier = Modifier.fillMaxWidth(),
    )
}

/** O [type] diz ao gerenciador de senhas se é a senha guardada ou uma nova, que ele pode sugerir. */
@Composable
private fun PasswordField(label: String, value: String, type: ContentType, onChange: (String) -> Unit) {
    OutlinedTextField(
        value, onChange,
        label = { Text(label) },
        singleLine = true,
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        modifier = Modifier.fillMaxWidth().semantics { contentType = type },
    )
}

@Composable
internal fun ErrorLine(message: UiText?) {
    if (message != null) Text(message.text(), color = MaterialTheme.colorScheme.error)
}

/** O erro é da tela que o mostrou: sair dela o apaga. */
@Composable
internal fun ClearErrorOnLeave(model: AccountViewModel) {
    DisposableEffect(Unit) { onDispose { model.error = null } }
}
