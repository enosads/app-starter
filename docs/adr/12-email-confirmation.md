# ADR 12 — Confirmar o e-mail não tranca a porta

## O problema

Quem cria a conta pode errar o próprio e-mail, e só descobre quando esquecer a senha. Pode também usar o e-mail de outra
pessoa. O app precisa saber quais endereços são de verdade.

## A decisão

1. **Cadastrou, entrou.** Não há passo de confirmação no cadastro: cada passo ali perde gente, e um e-mail que atrasa
   deixaria a pessoa do lado de fora.
2. **O convite mora no Perfil**, enquanto `email_verified` for falso. O código só sai quando a pessoa pede: o cadastro não
   depende do serviço de e-mail, e quem digitou o e-mail de outro não faz o app escrever para um estranho.
3. **Seis dígitos, 30 minutos, cinco tentativas**, e pedir outro aposenta o anterior. A tentativa se conta na mesma
   consulta que lê o código, para tentativas simultâneas não furarem o teto.
4. **Redefinir a senha também confirma**: o código chegou ao mesmo endereço. Entrar com Google ou Apple também
   ([ADR 15](15-social-sign-in.md)).
5. **O template não exige confirmação para nada.** Quando uma ação do seu app pedir (convidar alguém, pagar, escrever em
   público), confira `user.EmailVerifiedAt` no handler e responda 403 com um `type` próprio, para o app levar à tela.

Aqui, ao contrário do "esqueci a senha", a falha do envio **aparece** (502): a pessoa está logada, e dizer que o e-mail não
saiu não revela nada.

## O que foi descartado

- **Link no lugar do código.** Pede página na web, abre no navegador errado e os filtros de e-mail o visitam sozinhos.
- **Trancar o app até confirmar.** Troca um problema raro por um comum.
