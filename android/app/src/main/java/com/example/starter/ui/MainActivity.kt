package com.example.starter.ui

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.Person
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.currentBackStackEntryAsState
import androidx.navigation.compose.rememberNavController
import com.example.starter.R
import com.example.starter.StarterApplication
import com.example.starter.data.Notifications
import com.example.starter.data.Role
import com.example.starter.data.can

class MainActivity : ComponentActivity() {
    /** A tela que a notificação tocada pede (ADR 14). */
    private var screenToOpen by mutableStateOf<String?>(null)

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        screenToOpen = intent.getStringExtra(Notifications.SCREEN)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (savedInstanceState == null) screenToOpen = intent.getStringExtra(Notifications.SCREEN)
        val app = application as StarterApplication
        val factory = viewModelFactory {
            initializer { AccountViewModel(app.repository, app.cache) }
            initializer { NotesViewModel(app.repository, app.cache) }
            initializer { AdminViewModel(app.repository) }
        }
        setContent {
            StarterTheme {
                Root(viewModel(factory = factory), viewModel(factory = factory), viewModel(factory = factory), screenToOpen) {
                    screenToOpen = null
                }
            }
        }
    }
}

private enum class Screen(@StringRes val title: Int, val icon: ImageVector? = null) {
    NOTES(R.string.notes, Icons.Filled.Notifications),
    PROFILE(R.string.profile, Icons.Filled.Person),
    CONFIRM_EMAIL(R.string.confirm_email),
    CHANGE_PASSWORD(R.string.change_password),
    DELETE_ACCOUNT(R.string.delete_account),
    ADMIN(R.string.administration),
    PEOPLE(R.string.people),
    PERSON(R.string.permissions),
    FEATURES(R.string.features),
    CRASHES(R.string.crashes),
    CRASH(R.string.crash),
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun Root(
    account: AccountViewModel,
    notes: NotesViewModel,
    admin: AdminViewModel,
    screenToOpen: String?,
    onOpened: () -> Unit,
) {
    val navigation = rememberNavController()
    val entry by navigation.currentBackStackEntryAsState()
    val screen = Screen.entries.find { it.name == entry?.destination?.route } ?: Screen.NOTES
    var signingIn by rememberSaveable { mutableStateOf(false) }
    var composing by rememberSaveable { mutableStateOf(false) }
    val canPublish = account.user?.can(Role.PUBLISH) == true

    // Ao abrir e a cada volta do segundo plano: é assim que uma bandeira ligada agora chega
    // a quem já está com o app aberto.
    val context = LocalContext.current
    LifecycleStartEffect(Unit) {
        account.refresh()
        Notifications.fetchToken(context) { account.deviceTokenArrived() }
        onStopOrDispose { }
    }

    account.requiredUpdate?.let { release ->
        UpdateRequiredScreen(release.storeUrl)
        return
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(screen.title)) },
                navigationIcon = {
                    if (screen.icon == null) {
                        IconButton(onClick = { navigation.popBackStack() }) {
                            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.back))
                        }
                    }
                },
            )
        },
        bottomBar = {
            NavigationBar {
                for (tab in Screen.entries) {
                    val icon = tab.icon ?: continue
                    NavigationBarItem(
                        selected = screen == tab,
                        onClick = {
                            navigation.navigate(tab.name) {
                                popUpTo(Screen.NOTES.name)
                                launchSingleTop = true
                            }
                        },
                        icon = { Icon(icon, contentDescription = null) },
                        label = { Text(stringResource(tab.title)) },
                    )
                }
            }
        },
        floatingActionButton = {
            if (screen == Screen.NOTES && canPublish) {
                FloatingActionButton(onClick = { composing = true }) {
                    Icon(Icons.Filled.Add, contentDescription = stringResource(R.string.publish_note))
                }
            }
        },
    ) { padding ->
        NavHost(navigation, startDestination = Screen.NOTES.name, modifier = Modifier.padding(padding)) {
            composable(Screen.NOTES.name) { NotesScreen(notes, canPublish) }
            composable(Screen.PROFILE.name) {
                AccountScreen(
                    account,
                    onSignIn = { signingIn = true },
                    onConfirmEmail = { navigation.navigate(Screen.CONFIRM_EMAIL.name) },
                    onChangePassword = { navigation.navigate(Screen.CHANGE_PASSWORD.name) },
                    onDeleteAccount = { navigation.navigate(Screen.DELETE_ACCOUNT.name) },
                    onAdmin = { navigation.navigate(Screen.ADMIN.name) },
                )
            }
            composable(Screen.CONFIRM_EMAIL.name) { ConfirmEmailScreen(account, { navigation.popBackStack() }) }
            composable(Screen.CHANGE_PASSWORD.name) { ChangePasswordScreen(account, { navigation.popBackStack() }) }
            composable(Screen.DELETE_ACCOUNT.name) { DeleteAccountScreen(account, { navigation.popBackStack() }) }
            composable(Screen.ADMIN.name) {
                AdminScreen(
                    { navigation.navigate(Screen.PEOPLE.name) },
                    { navigation.navigate(Screen.FEATURES.name) },
                    { navigation.navigate(Screen.CRASHES.name) },
                )
            }
            composable(Screen.PEOPLE.name) {
                PeopleScreen(admin) {
                    admin.selected = it.id
                    navigation.navigate(Screen.PERSON.name)
                }
            }
            composable(Screen.PERSON.name) { PersonScreen(admin, account.user?.id) }
            composable(Screen.FEATURES.name) { FeaturesScreen(admin, onChanged = account::refresh) }
            composable(Screen.CRASHES.name) {
                CrashesScreen(admin) {
                    admin.openCrash = it
                    navigation.navigate(Screen.CRASH.name)
                }
            }
            composable(Screen.CRASH.name) { admin.openCrash?.let { CrashScreen(it) } }
        }
    }

    // Tela nova que se abra por notificação entra aqui; nome que este app não conhece só abre o app.
    LaunchedEffect(screenToOpen) {
        if (screenToOpen == "notes") {
            navigation.popBackStack(Screen.NOTES.name, inclusive = false)
            notes.load()
        }
        if (screenToOpen != null) onOpened()
    }

    if (composing) NoteEditorSheet(notes) { composing = false }
    // A sessão expirada sobe **por cima** da tela, e mora aqui para valer em todas (ADR 05).
    // Fechar sem entrar é desistir da conta neste aparelho.
    if (signingIn || account.expired) {
        SignInSheet(account) {
            signingIn = false
            if (account.expired) account.giveUp()
        }
    }
}
