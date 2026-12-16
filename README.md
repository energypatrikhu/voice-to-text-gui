# Üdvözlet
Ez az alkalmazás a régi [voice-to-text](https://github.com/energypatrikhu/voice-to-text) új, átdolgozott verziója,
az új gui-alkalmazáshoz nem szükséges telepíteni a **Google Chrome-ot**, mivel az alkalmazásba van építve.

# Hogyan működik?
Ez az alkalmazás a Google [Beszédfelismerő motorját](https://developer.mozilla.org/en-US/docs/Web/API/SpeechRecognition) használja a [Web Speech API](https://developer.mozilla.org/en-US/docs/Web/API/Web_Speech_API/Using_the_Web_Speech_API)-ból a [Puppeteer Core](https://github.com/puppeteer/puppeteer) segítségével a beszéd szöveggé alakításához,
és mivel a *Chromium* nem támogatja, mivel hiányzik az API-kulcs(?),
tehát a *Google Chrome* köré kell építenem, mivel az API kulcs(?) be van építve.

# Figyelem
Az alkalmazás nem teljes, és biztosan lesznek benne hibák, de igyekszem mindent megtenni, hogy kijavítsam őket.

# Hozzájárulás
Ha bármilyen problémád van, vagy ötleteid vannak új funkciókkal kapcsolatban, nyugodtan írj egy *issue*-t, vagy kérj *pull request*-et.

<p align="right">
~ EnergyPatrikHU
</p>

---

# Welcome
This app is the new reworked version of the old [voice-to-text](https://github.com/energypatrikhu/voice-to-text) that is longer mantained,
the new gui app doesn't require you to have **Google Chrome** installed as it is boundled into the main app.

# How does it work?
This app uses Google's [Speech Recognition Engine](https://developer.mozilla.org/en-US/docs/Web/API/SpeechRecognition) from [Web Speech API](https://developer.mozilla.org/en-US/docs/Web/API/Web_Speech_API/Using_the_Web_Speech_API) via [Puppeteer Core](https://github.com/puppeteer/puppeteer) to turn Speech into text,
and because *Chromium* does not support it as it is missing the API key(?),
so I have to build it around *Google Chrome* as the API key(?) is built in.

# Warning
The app is not complete, and it sure will have bugs, but i'll try my best to fix them. 

# Contributing
If you have any issues or have ideas for new features, feel free to write an *issue* or make a *pull request*.

# Environment
`bun run dev` loads `.env.dev`, `bun run release` loads `.env.prod`, and `bun run release:beta` loads `.env.prod.beta`. Use dotenv syntax (`KEY=value`), not JSON.

Release files need `GH_TOKEN`, as shown in `.env.example`, with permission to create GitHub releases. Keep these files private; they are ignored by Git. GitHub Actions supplies `GH_TOKEN` separately. Variables already set in the environment take precedence over values in the files.

<p align="right">
~ EnergyPatrikHU
</p>
