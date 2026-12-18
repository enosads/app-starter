package com.example.starter.data

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource

/**
 * Um texto para a tela, dito por quem não tem tela. A camada de dados não conhece o idioma: quem
 * resolve é a composição, e por isso o texto acompanha a troca de idioma com o app aberto.
 */
sealed interface UiText {
    /** Já veio pronto, do servidor e no idioma certo. */
    data class Plain(val value: String) : UiText

    data class Resource(@StringRes val id: Int, val arguments: List<Any>) : UiText {
        constructor(@StringRes id: Int, vararg arguments: Any) : this(id, arguments.toList())
    }

    @Composable
    fun text(): String = when (this) {
        is Plain -> value
        is Resource -> stringResource(id, *arguments.toTypedArray())
    }
}
