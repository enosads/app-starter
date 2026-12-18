package com.example.starter

import com.example.starter.data.Api
import com.example.starter.data.OpenRoute
import com.example.starter.data.OptionalSession
import java.lang.reflect.Method
import java.lang.reflect.Modifier
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.HTTP
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.PUT

/**
 * As marcas do Api.kt conferidas contra o `router.go`, rota por rota.
 *
 * Quem decide se uma rota responde sem sessão é o middleware do router, e a marca no cliente
 * é uma cópia dessa decisão. Os dois lados estão no mesmo commit, e é barato perguntar ao
 * original. Pega também o caminho digitado errado: rota sem par no router é 404 esperando a
 * próxima release.
 */
class PublicRoutesTest {
    private enum class Gate(val written: String) {
        OPEN("@OpenRoute"),
        OPTIONAL("@OptionalSession"),
        SESSION("sem marca"),
    }

    @Test
    fun everyRouteExistsInTheRouterWithTheSameGate() {
        val backend = backendGates()
        val app = apiMethods()
        assertTrue("nenhuma rota lida do router.go: o parser quebrou", backend.isNotEmpty())
        assertTrue("nenhuma rota lida do Api.kt: a reflexão quebrou", app.isNotEmpty())

        val problems = app.mapNotNull { method ->
            val route = routeOf(method)
            val expected = backend[route]
            val mark = markOf(method)
            when {
                expected == null -> "Api.${method.name}: $route não existe no router.go"
                expected != mark -> "Api.${method.name} ($route): está '${mark.written}', e o router pede '${expected.written}'"
                else -> null
            }
        }
        assertEquals("o Api.kt desencontrou do router.go", emptyList<String>(), problems)
    }

    private fun backendGates(): Map<String, Gate> =
        repoFile("backend/internal/api/router.go")
            .split("huma.Operation{").drop(1)
            .mapNotNull { block ->
                // O bloco vai até o fecho do `huma.Register`, com o handler: `}, s.alguma)`.
                val body = block.substringBefore("}, s.")
                val verb = Regex("""Method:\s+http\.Method(\w+)""").find(body)?.groupValues?.get(1)
                val path = Regex("Path:\\s+\"([^\"]+)\"").find(body)?.groupValues?.get(1)
                if (verb == null || path == null) return@mapNotNull null
                "${verb.uppercase()} ${normalize(path)}" to when {
                    "s.authenticated" in body -> Gate.SESSION
                    "s.optionalAuth" in body -> Gate.OPTIONAL
                    else -> Gate.OPEN
                }
            }.toMap()

    /** Só o que o Retrofit também enxerga: o `$default` que o Kotlin gera não é rota. */
    private fun apiMethods(): List<Method> =
        Api::class.java.methods.filter { Modifier.isAbstract(it.modifiers) && !it.isSynthetic }

    private fun routeOf(method: Method): String = method.annotations.firstNotNullOfOrNull {
        when (it) {
            is GET -> "GET ${normalize(it.value)}"
            is POST -> "POST ${normalize(it.value)}"
            is PUT -> "PUT ${normalize(it.value)}"
            is PATCH -> "PATCH ${normalize(it.value)}"
            is DELETE -> "DELETE ${normalize(it.value)}"
            is HTTP -> "${it.method.uppercase()} ${normalize(it.path)}"
            else -> null
        }
    } ?: error("Api.${method.name} não tem verbo HTTP que este teste conheça")

    private fun markOf(method: Method): Gate {
        val open = method.isAnnotationPresent(OpenRoute::class.java)
        val optional = method.isAnnotationPresent(OptionalSession::class.java)
        check(!(open && optional)) { "Api.${method.name} tem as duas marcas, e elas se excluem" }
        return if (open) Gate.OPEN else if (optional) Gate.OPTIONAL else Gate.SESSION
    }

    /** O Retrofit escreve o caminho sem a barra, e o nome do parâmetro é escolha de cada lado. */
    private fun normalize(path: String) = "/" + path.removePrefix("/").replace(Regex("""\{[^}]*\}"""), "{}")
}
