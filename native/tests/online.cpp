#include "Online.h"
#include <fstream>
#include <iostream>
#include <thread>
using namespace meadow;
int main() {
    std::ifstream file("Content/rules.json");
    Rules rules;
    if (!rules.load(std::string(std::istreambuf_iterator<char>(file), {})))
        return 1;
    Combat sim(rules);
    using namespace std::chrono;
    for (int room = 1; room <= 3; room++) {
        // Force an early KO for the vote path, then exercise the timeout path with normal stats.
        auto originalAttack = rules.heroes[tabby].attack;
        if (room == 1)
            rules.heroes[tabby].attack = 1000;
        std::vector<std::unique_ptr<Online>> clients;
        InputBuffer input[6]{};
        for (int i = 0; i < room * 2; i++)
            clients.push_back(std::make_unique<Online>(sim, room, 1 + i % 5));
        auto start = steady_clock::now();
        while (steady_clock::now() - start < seconds(12)) {
            int n = 0;
            for (int i = 0; i < room * 2; i++) {
                auto &c = *clients[i];
                if (c.phase == Online::Failed) {
                    std::cerr << c.error << " frame=" << c.frame << "\n";
                    return 2;
                }
                if (c.phase == Online::Finished) {
                    n++;
                    continue;
                }
                int mask = c.frame < 50 ? (i < room ? 8 : 4) : c.frame % 20 < 10 ? 16 : 0;
                if (room == 1)
                    mask = c.frame < 31 ? (i ? 4 : 8) : (i && c.frame >= 65 ? 16 : 0);
                input[i].update(mask);
                c.tick(input[i]);
            }
            if (n == room * 2)
                break;
            std::this_thread::sleep_for(milliseconds(12));
        }
        for (auto &c : clients) {
            if (room == 1 && (c->players.empty() || !c->players.front().finished || c->remaining == 0))
                return 5;
            if (c->phase != Online::Finished || c->frame < 60) {
                std::cerr << "room " << room << " phase=" << c->phase << " frame=" << c->frame;
                return 3;
            }
            for (int j = 0; j < room * 2; j++) {
                auto &a = clients.front()->players[j];
                auto &b = c->players[j];
                if (a.hp != b.hp || a.x != b.x || a.y != b.y || a.state != b.state || a.deaths != b.deaths)
                    return 4;
            }
        }
        rules.heroes[tabby].attack = originalAttack;
        std::cout << room << "v" << room << " agreed at frame " << clients.front()->frame << "\n";
    }
}
