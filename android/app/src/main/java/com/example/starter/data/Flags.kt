package com.example.starter.data

import android.content.Context
import android.content.SharedPreferences
import androidx.compose.runtime.mutableStateMapOf

/**
 * As bandeiras de recurso: o que já está construído e ainda não deve aparecer, ligado sem
 * publicar versão nova. A bandeira é de **apresentação**: desligada, ela esconde a tela, e
 * não revoga permissão.
 *
 * Acrescentar ou apagar uma são três arquivos no mesmo commit: [factoryDefaults] aqui,
 * `factoryDefaults` no `Flags.swift` e `knownFlags` no `features.go`. O `FlagParityTest`
 * compara os três. Quando o recurso entrar de vez, apague a bandeira.
 */
object Flags {
    /** Chave → valor de fábrica: o que vale antes de o servidor falar. */
    val factoryDefaults: Map<String, Boolean> = mapOf(
        "note_share" to false,
    )

    /** Compartilhar um aviso. */
    val noteShare: Boolean get() = FeatureFlags.isOn("note_share")
}

/**
 * O último valor conhecido de cada bandeira, guardado neste aparelho. O mapa é de estado:
 * quem o lê dentro de uma composição recompõe quando o servidor muda a bandeira.
 *
 * Sem `Context` na construção, porque os testes rodam na JVM; quem o entrega é o [start].
 */
object FeatureFlags {
    private val remote = mutableStateMapOf<String, Boolean>()
    private var prefs: SharedPreferences? = null

    fun start(context: Context) {
        val stored = context.getSharedPreferences("feature_flags", Context.MODE_PRIVATE)
        prefs = stored
        remote.clear()
        for ((key, value) in stored.all) if (value is Boolean) remote[key] = value
    }

    fun isOn(key: String): Boolean = remote[key] ?: Flags.factoryDefaults[key] ?: false

    /**
     * Guarda o mapa inteiro, e não um merge: chave que o servidor deixou de mandar tem de
     * voltar ao valor de fábrica.
     */
    fun apply(values: Map<String, Boolean>) {
        remote.clear()
        remote.putAll(values)
        val editor = prefs?.edit()?.clear() ?: return
        for ((key, value) in values) editor.putBoolean(key, value)
        editor.apply()
    }
}
