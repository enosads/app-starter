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
import com.example.starter.data.can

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
            Text("You can read the notes without an account.")
            Button(onClick = onSignIn, modifier = Modifier.fillMaxWidth()) { Text("Sign in") }
            return@FormColumn
        }
        Text(user.name, style = MaterialTheme.typography.titleLarge)
        Text(user.email)
        if (user.can(Role.TESTS)) {
            OutlinedButton(
                onClick = { model.openTestNotebook(browser::openUri) },
                enabled = !model.busy,
                modifier = Modifier.fillMaxWidth(),
            ) { Text("Test notebook") }
        }
        ErrorLine(model.error)
        OutlinedButton(onClick = onChangePassword, modifier = Modifier.fillMaxWidth()) { Text("Change password") }
        OutlinedButton(onClick = onDeleteAccount, modifier = Modifier.fillMaxWidth()) { Text("Delete account") }
        TextButton(onClick = model::signOut, modifier = Modifier.fillMaxWidth()) { Text("Sign out") }
    }
}

@Composable
fun ChangePasswordScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var current by remember { mutableStateOf("") }
    var new by remember { mutableStateOf("") }
    ClearErrorOnLeave(model)
    FormColumn(modifier) {
        PasswordField("Current password", current) { current = it }
        PasswordField("New password", new) { new = it }
        Text("The other devices you signed in on will ask for the new password.")
        ErrorLine(model.error)
        Button(
            onClick = { model.changePassword(current, new, onDone) },
            enabled = current.isNotEmpty() && new.isNotEmpty() && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("Change password") }
    }
}

/** As lojas exigem que a exclusão exista **dentro** do app. */
@Composable
fun DeleteAccountScreen(model: AccountViewModel, onDone: () -> Unit, modifier: Modifier = Modifier) {
    var password by remember { mutableStateOf("") }
    var confirming by remember { mutableStateOf(false) }
    ClearErrorOnLeave(model)
    FormColumn(modifier) {
        Text("The account and your data are deleted, and this cannot be undone.")
        PasswordField("Password", password) { password = it }
        ErrorLine(model.error)
        Button(
            onClick = { confirming = true },
            enabled = password.isNotEmpty() && !model.busy,
            modifier = Modifier.fillMaxWidth(),
        ) { Text("Delete account") }
    }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text("Delete the account for good?") },
            confirmButton = {
                TextButton(onClick = { confirming = false; model.deleteAccount(password, onDone) }) {
                    Text("Delete account")
                }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text("Cancel") } },
        )
    }
}

private enum class SignInMode(val title: String, val action: String) {
    SIGN_IN("Sign in", "Sign in"),
    SIGN_UP("Create account", "Create account"),
    ASK_CODE("Recover password", "Send code"),
    USE_CODE("Recover password", "Change password and sign in"),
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
            if (model.expired) Text("Your session expired. Sign in again to continue.")
            if (mode == SignInMode.SIGN_UP) {
                OutlinedTextField(name, { name = it }, label = { Text("Name") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            }
            OutlinedTextField(
                email, { email = it },
                label = { Text("Email") },
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Email),
                modifier = Modifier.fillMaxWidth(),
            )
            if (mode == SignInMode.USE_CODE) {
                OutlinedTextField(
                    code, { code = it },
                    label = { Text("6-digit code") },
                    singleLine = true,
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
            if (mode != SignInMode.ASK_CODE) {
                PasswordField(if (mode == SignInMode.USE_CODE) "New password" else "Password", password) { password = it }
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
                TextButton(onClick = { change(SignInMode.SIGN_UP) }) { Text("Create account") }
                TextButton(onClick = { change(SignInMode.ASK_CODE) }) { Text("I forgot my password") }
            } else {
                TextButton(onClick = { change(SignInMode.SIGN_IN) }) { Text("I already have an account") }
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
