package com.example.starter.data

import android.Manifest.permission.POST_NOTIFICATIONS
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.example.starter.R
import com.example.starter.StarterApplication
import com.example.starter.ui.MainActivity
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch

/**
 * As notificações push (ADR 14), pelo Firebase. Sem o `google-services.json` o Firebase não
 * inicia, [available] é falso e o app funciona igual.
 */
object Notifications {
    /** O mesmo nome está no `AndroidManifest.xml`. */
    const val CHANNEL = "notes"

    /** A tela que a notificação tocada pede. */
    const val SCREEN = "screen"

    /** O token deste aparelho, para sair da conta calá-lo. */
    @Volatile
    var deviceToken: String? = null
        internal set

    fun available(context: Context): Boolean = FirebaseApp.getApps(context).isNotEmpty()

    /** Antes do Android 13 a permissão já vem dada. */
    fun allowed(context: Context): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
            ContextCompat.checkSelfPermission(context, POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    /** Sem canal a notificação não aparece, e ninguém avisa. */
    fun createChannel(context: Context) {
        val channel = NotificationChannel(CHANNEL, context.getString(R.string.notes), NotificationManager.IMPORTANCE_DEFAULT)
        context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
    }

    /** O sistema troca o token sem avisar, e por isso se pergunta a cada abertura. */
    fun fetchToken(context: Context, onToken: (String) -> Unit) {
        if (!available(context)) return
        FirebaseMessaging.getInstance().token
            .addOnSuccessListener {
                deviceToken = it
                onToken(it)
            }
            .addOnFailureListener { Log.w("Notifications", "no device token", it) }
    }
}

class MessagingService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        Notifications.deviceToken = token
        val repository = (application as StarterApplication).repository
        if (repository.hasSession) {
            CoroutineScope(Dispatchers.IO).launch { repository.registerDevice(token) }
        }
    }

    /** Só com o app aberto: em segundo plano, quem mostra é o próprio sistema. */
    override fun onMessageReceived(message: RemoteMessage) {
        val content = message.notification ?: return
        if (!Notifications.allowed(this)) return
        val id = message.messageId.hashCode()
        val open = Intent(this, MainActivity::class.java)
            .putExtra(Notifications.SCREEN, message.data[Notifications.SCREEN])
            .addFlags(Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        val notification = NotificationCompat.Builder(this, Notifications.CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(content.title)
            .setContentText(content.body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(content.body))
            .setAutoCancel(true)
            .setContentIntent(
                PendingIntent.getActivity(this, id, open, PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE),
            )
            .build()
        try {
            NotificationManagerCompat.from(this).notify(id, notification)
        } catch (e: SecurityException) {
            Log.w("Notifications", "the permission was taken away meanwhile", e)
        }
    }
}
