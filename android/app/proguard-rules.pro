# As regras do R8 deste app. As das bibliotecas (Retrofit, OkHttp, serialização, Firebase) vêm
# com elas. Código alcançado **por nome**, em texto, é o que o R8 não enxerga: o teste de JVM
# roda sem ele, então confira no aparelho com o build de `release`.

# A pilha de uma falha com o arquivo e a linha, e não só o método.
-keepattributes SourceFile,LineNumberTable

# Encolhe, e não troca os nomes: a pilha de uma falha chega legível sem precisar do mapa de cada
# versão. Custa algumas centenas de KB.
-dontobfuscate

# O Credential Manager acha o Google Play Services pelo nome da classe (ADR 15).
-keep class androidx.credentials.playservices.** { *; }
