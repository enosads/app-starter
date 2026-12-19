package com.example.starter.data

import android.content.Context
import androidx.credentials.CredentialManager
import androidx.credentials.CustomCredential
import androidx.credentials.GetCredentialRequest
import androidx.credentials.exceptions.GetCredentialCancellationException
import androidx.credentials.exceptions.GetCredentialException
import com.example.starter.R
import com.google.android.libraries.identity.googleid.GetSignInWithGoogleOption
import com.google.android.libraries.identity.googleid.GoogleIdTokenCredential

/**
 * Entrar com o Google (ADR 15). O app só pega o token de identidade: quem o confere é o servidor.
 * A Apple não tem caminho no Android, e quem entrou por ela no iPhone cria uma senha.
 */
object SocialAuth {
    /** Nulo quando a pessoa desistiu. [context] é o da tela: a folha do Google abre por cima dela. */
    suspend fun googleIdToken(context: Context, clientId: String): String? {
        val request = GetCredentialRequest.Builder()
            .addCredentialOption(GetSignInWithGoogleOption.Builder(clientId).build()).build()
        return try {
            val credential = CredentialManager.create(context).getCredential(context, request).credential
            check(credential is CustomCredential) { "the provider answered with ${credential.type}" }
            GoogleIdTokenCredential.createFrom(credential.data).idToken
        } catch (_: GetCredentialCancellationException) {
            null
        } catch (e: GetCredentialException) {
            throw ApiException("google", UiText.Resource(R.string.could_not_sign_in)).apply { initCause(e) }
        }
    }
}
