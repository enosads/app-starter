package com.example.starter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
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
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.example.starter.data.Role

@Composable
fun AccountScreen(
    model: AccountViewModel,
    onSignIn: () -> Unit,
    onChangePassword: () -> Unit,
    onDeleteAccount: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val browser = LocalUriHandler.current
    FormColumn(modifier) {
        val user = model.user
        if (user == null) {
            Text("Dá para ler os avisos sem conta.")
            Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) { Text("Entrar") }
            return@FormColumn
        }
        Text(user.name, style = MaterialTheme.typography.titleLarge)
        Text(user.email)
        if (user.can(Role.TESTS)) {
            OutlinedButton(
                onClick = { model.openTestNotebook(browser::openUri) },
                enabled = !model.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text("Caderno de testes") }
        }
        ErrorLine(model.error)
        OutlinedButton(onClick = onChangePassword, modifier = Modifier.fillMaxWidth()) { Text("Trocar senha") }
        OutlinedButton(onClick = onDeleteAccount, modifier = Modifier.fillMaxWidth()) { Text("Excluir conta") }
        TextButton(onClick = model::signOut, modifier = Modifier.fillMaxWidth()) { Text("Sair") }
    }
}

@Composable
fun ChangePasswordScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var current by remember { mutableStateOf("") }
    var new by remember { mutableStateOf("") }
    ClearErrorOnLeave(model)
    FormColumn(modifier) {
        PasswordField("Senha atual", current) { current = it }
        PasswordField("Senha nova", new) { new = it }
        Text("Os outros aparelhos em que você entrou vão pedir a senha nova.")
        ErrorLine(model.error)
        Button(
            onClick = { model.changePassword(current, new, onDone) },
            enabled = current.isNotEmpty() && new.isNotEmpty() && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("Trocar senha") }
    }
}

/** As lojas exigem que a exclusão exista **dentro** do app. */
@Composable
fun DeleteAccountScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var password by remember { mutableStateOf("") }
    var confirming by remember { mutableStateOf(false) }
    ClearErrorOnLeave(model)
    FormColumn(modifier) {
        Text("A conta e os seus dados são apagados, e isso não tem volta.")
        PasswordField("Senha", password) { password = it }
        ErrorLine(model.error)
        Button(
            onClick = { confirming = true },
            enabled = password.isNotEmpty() && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("Excluir conta") }
    }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text("Excluir a conta de vez?") },
            confirmButton = {
                TextButton(onClick = { confirming = false; model.deleteAccount(password, onDone) }) {
                    Text("Excluir conta")
                }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text("Cancelar") } },
        )
    }
}

private enum class SignInMode(val title: String, val action: String) {
    SIGN_IN("Entrar", "Entrar"),
    SIGN_UP("Criar conta", "Criar conta"),
    ASK_CODE("Recuperar senha", "Enviar código"),
    USE_CODE("Recuperar senha", "Trocar senha e entrar"),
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
        FormColumn(Modifier.imePadding()) {
            Text(mode.title, style = MaterialTheme.typography.titleLarge)
            if (model.expired) Text("Sua sessão expirou. Entre de novo para continuar.")
            if (mode == SignInMode.SIGN_UP) {
                OutlinedTextField(name, { name = it }, label = { Text("Nome") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
            OutlinedTextField(
                email, { email = it },
                label = { Text("E-mail") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                modifier = Modifier.fillMaxWidth(),
            )
            if (mode == SignInMode.USE_CODE) {
                OutlinedTextField(
                    code, { code = it },
                    label = { Text("Código de 6 dígitos") },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (mode != SignInMode.ASK_CODE) {
                PasswordField(if (mode == SignInMode.USE_CODE) "Senha nova" else "Senha", password) { password = it }
            }
            ErrorLine(model.error)
            Button(
                onClick = {
                    when (mode) {
                        SignInMode.SIGN_IN -> model.signIn(email, password, onDismiss)
                        SignInMode.SIGN_UP -> model.signUp(name, email, password, onDismiss)
                        SignInMode.ASK_CODE -> model.requestPasswordCode(email) { change(SignInMode.USE_CODE) }
                        SignInMode.USE_CODE -> model.resetPassword(email, code, password, onDismiss)
                    }
                },
                enabled = !model.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text(mode.action) }
            if (mode == SignInMode.SIGN_IN) {
                TextButton(onClick = { change(SignInMode.SIGN_UP) }) { Text("Criar conta") }
                TextButton(onClick = { change(SignInMode.ASK_CODE) }) { Text("Esqueci a senha") }
            } else {
                TextButton(onClick = { change(SignInMode.SIGN_IN) }) { Text("Já tenho conta") }
            }
        }
    }
}

// --- as peças dos formulários ---

@Composable
private fun FormColumn(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) {
    Column(
        modifier = modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
        content = content,
    )
}

@Composable
private fun PasswordField(label: String, value: String, onChange: (String) -> Unit) {
    OutlinedTextField(
        value, onChange,
        label = { Text(label) },
        singleLine = true,
        visualTransformation = PasswordVisualTransformation(),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
internal fun ErrorLine(message: String?) {
    if (message != null) Text(message, color = MaterialTheme.colorScheme.error)
}

/** O erro é da tela que o mostrou: sair dela o apaga. */
@Composable
private fun ClearErrorOnLeave(model: AccountViewModel) {
    DisposableEffect(Unit) { onDispose { model.error = null } }
}
